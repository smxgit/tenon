// Package app is Tenon's lifecycle engine.
//
// A [Lifecycle] holds named components in registration order. When it runs,
// it calls Start on every [Starter] in that order, hands control to a serve
// function, then calls Stop on every [Stopper] in reverse order. A typed
// registry lets components share values during wiring; it freezes as soon as
// the lifecycle runs, so no request can reach it.
//
// The package depends on the standard library only and knows nothing about
// HTTP, configuration or logging.
package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// DefaultStopTimeout is the time all Stop calls share when no
// [WithStopTimeout] option is given.
const DefaultStopTimeout = 30 * time.Second

// ErrAlreadyRun is returned by [Lifecycle.Run] when the lifecycle has already
// run. A lifecycle runs once.
var ErrAlreadyRun = errors.New("app: lifecycle already run")

// Starter is implemented by components that need to do work before the
// application serves requests, such as opening a connection pool.
type Starter interface {
	Start(ctx context.Context) error
}

// Stopper is implemented by components that release resources when the
// application shuts down.
type Stopper interface {
	Stop(ctx context.Context) error
}

// Component is a value registered with [Lifecycle.Add].
type Component struct {
	// Name identifies the component in errors and logs.
	Name string
	// Value is the component itself.
	Value any
}

// Lifecycle registers components and starts and stops them in order.
// The zero value is not usable; call [New].
type Lifecycle struct {
	mu         sync.Mutex
	components []Component
	registry   map[any]any
	frozen     bool
}

// New returns an empty lifecycle.
func New() *Lifecycle {
	return &Lifecycle{registry: make(map[any]any)}
}

// Add registers a named component. If it implements [Starter], it is started
// after the components added before it; if it implements [Stopper], it is
// stopped before them.
//
// Add panics if the name is empty or already used, or if the lifecycle has
// already run.
func (l *Lifecycle) Add(name string, c any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.frozen {
		panic(fmt.Errorf("app: component %q added after the lifecycle started", name))
	}
	if name == "" {
		panic(errors.New("app: component name is empty"))
	}
	if c == nil {
		panic(fmt.Errorf("app: component %q is nil", name))
	}
	for _, existing := range l.components {
		if existing.Name == name {
			panic(fmt.Errorf("app: component %q added twice", name))
		}
	}
	l.components = append(l.components, Component{Name: name, Value: c})
}

// Components returns the registered components in registration order.
// Callers use it to find components that implement other interfaces, such as
// health checks.
func (l *Lifecycle) Components() []Component {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Component(nil), l.components...)
}

// typeKey is the registry key for values of type T. Two instantiations with
// different T are different types, so they never collide, and no reflection
// is needed.
type typeKey[T any] struct{}

// typeName returns a readable name for T, interfaces included. It is used in
// panic messages during wiring only.
func typeName[T any]() string {
	return strings.TrimPrefix(fmt.Sprintf("%T", (*T)(nil)), "*")
}

// Provide stores v in the registry under its type T, so that other starters
// can get it with [Lifecycle.Need]. Provide only works during wiring.
//
// Provide panics if a value of type T was already provided or if the
// lifecycle has already run.
func (l *Lifecycle) Provide[T any](v T) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.frozen {
		panic(fmt.Errorf("app: Provide[%s] called after the lifecycle started", typeName[T]()))
	}
	if _, ok := l.registry[typeKey[T]{}]; ok {
		panic(fmt.Errorf("app: a value of type %s was already provided", typeName[T]()))
	}
	l.registry[typeKey[T]{}] = v
}

// Need returns the value of type T stored by [Lifecycle.Provide].
//
// Need panics if no value of type T was provided or if the lifecycle has
// already run: a missing dependency is a wiring error that must stop startup.
func (l *Lifecycle) Need[T any]() T {
	v, ok := l.Lookup[T]()
	if !ok {
		panic(fmt.Errorf("app: no value of type %s was provided", typeName[T]()))
	}
	return v
}

// Lookup returns the value of type T stored by [Lifecycle.Provide] and
// whether one was found. Use it for optional dependencies.
//
// Lookup panics if the lifecycle has already run.
func (l *Lifecycle) Lookup[T any]() (T, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.frozen {
		panic(fmt.Errorf("app: registry read for %s after the lifecycle started", typeName[T]()))
	}
	v, ok := l.registry[typeKey[T]{}]
	if !ok {
		var zero T
		return zero, false
	}
	return v.(T), true
}

// Option configures [Lifecycle.Run].
type Option func(*runOptions)

type runOptions struct {
	stopTimeout time.Duration
}

// WithStopTimeout sets the time all Stop calls share. A zero or negative
// duration means no deadline.
func WithStopTimeout(d time.Duration) Option {
	return func(o *runOptions) { o.stopTimeout = d }
}

// Run freezes the registry, starts every [Starter] in registration order,
// then calls serve. When serve returns, Run stops every [Stopper] in reverse
// order and returns the errors of serve and of the Stop calls, joined.
//
// If a Start call fails, the components registered before it are stopped in
// reverse order, serve is not called, and Run returns the Start error joined
// with any Stop errors.
//
// serve should return when ctx is done. If it then returns ctx's error, Run
// treats the shutdown as clean. Stop calls get a context that is not
// cancelled with ctx, bounded by the stop timeout.
func (l *Lifecycle) Run(ctx context.Context, serve func(context.Context) error, opts ...Option) error {
	o := runOptions{stopTimeout: DefaultStopTimeout}
	for _, opt := range opts {
		opt(&o)
	}

	l.mu.Lock()
	if l.frozen {
		l.mu.Unlock()
		return ErrAlreadyRun
	}
	l.frozen = true
	l.registry = nil
	components := append([]Component(nil), l.components...)
	l.mu.Unlock()

	for i, c := range components {
		s, ok := c.Value.(Starter)
		if !ok {
			continue
		}
		if err := s.Start(ctx); err != nil {
			startErr := fmt.Errorf("app: start %q: %w", c.Name, err)
			return errors.Join(startErr, stopAll(ctx, components[:i], o.stopTimeout))
		}
	}

	serveErr := serve(ctx)
	if serveErr != nil && ctx.Err() != nil && errors.Is(serveErr, ctx.Err()) {
		serveErr = nil
	}
	return errors.Join(serveErr, stopAll(ctx, components, o.stopTimeout))
}

// stopAll stops components in reverse order. Every Stopper is called, even
// after an error or once the deadline has passed, so that each one can at
// least release what it can without waiting.
func stopAll(parent context.Context, components []Component, timeout time.Duration) error {
	ctx := context.WithoutCancel(parent)
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	var errs []error
	for _, c := range slices.Backward(components) {
		s, ok := c.Value.(Stopper)
		if !ok {
			continue
		}
		if err := s.Stop(ctx); err != nil {
			errs = append(errs, fmt.Errorf("app: stop %q: %w", c.Name, err))
		}
	}
	return errors.Join(errs...)
}
