package app

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// recorder collects lifecycle calls in order.
type recorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *recorder) add(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, s)
}

func (r *recorder) list() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.calls)
}

// comp is a component that records its calls and can fail on demand.
type comp struct {
	name     string
	rec      *recorder
	startErr error
	stopErr  error
	stopWait bool // block in Stop until ctx is done
}

func (c *comp) Start(ctx context.Context) error {
	c.rec.add("start " + c.name)
	return c.startErr
}

func (c *comp) Stop(ctx context.Context) error {
	c.rec.add("stop " + c.name)
	if c.stopWait {
		<-ctx.Done()
		return ctx.Err()
	}
	return c.stopErr
}

// startOnly implements Starter but not Stopper.
type startOnly struct {
	name string
	rec  *recorder
}

func (c startOnly) Start(context.Context) error { c.rec.add("start " + c.name); return nil }

// stopOnly implements Stopper but not Starter.
type stopOnly struct {
	name string
	rec  *recorder
}

func (c stopOnly) Stop(context.Context) error { c.rec.add("stop " + c.name); return nil }

func noServe(context.Context) error { return nil }

func TestRunStartsInOrderAndStopsInReverse(t *testing.T) {
	rec := &recorder{}
	l := New()
	l.Add("a", &comp{name: "a", rec: rec})
	l.Add("b", startOnly{name: "b", rec: rec})
	l.Add("c", stopOnly{name: "c", rec: rec})
	l.Add("plain", struct{}{})
	l.Add("d", &comp{name: "d", rec: rec})

	err := l.Run(t.Context(), func(context.Context) error {
		rec.add("serve")
		return nil
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []string{"start a", "start b", "start d", "serve", "stop d", "stop c", "stop a"}
	if got := rec.list(); !slices.Equal(got, want) {
		t.Fatalf("calls = %q, want %q", got, want)
	}
}

func TestRunStartFailureStopsEarlierComponents(t *testing.T) {
	rec := &recorder{}
	boom := errors.New("boom")
	l := New()
	l.Add("a", &comp{name: "a", rec: rec})
	l.Add("b", &comp{name: "b", rec: rec})
	l.Add("c", &comp{name: "c", rec: rec, startErr: boom})
	l.Add("d", &comp{name: "d", rec: rec})

	served := false
	err := l.Run(t.Context(), func(context.Context) error { served = true; return nil })
	if !errors.Is(err, boom) {
		t.Fatalf("Run error = %v, want %v", err, boom)
	}
	if !strings.Contains(err.Error(), `start "c"`) {
		t.Errorf("error %q does not name the component", err)
	}
	if served {
		t.Error("serve was called after a failed start")
	}
	want := []string{"start a", "start b", "start c", "stop b", "stop a"}
	if got := rec.list(); !slices.Equal(got, want) {
		t.Fatalf("calls = %q, want %q", got, want)
	}
}

func TestRunJoinsStopErrors(t *testing.T) {
	rec := &recorder{}
	errA, errB := errors.New("a failed"), errors.New("b failed")
	l := New()
	l.Add("a", &comp{name: "a", rec: rec, stopErr: errA})
	l.Add("b", &comp{name: "b", rec: rec, stopErr: errB})
	l.Add("c", &comp{name: "c", rec: rec})

	err := l.Run(t.Context(), noServe)
	if !errors.Is(err, errA) || !errors.Is(err, errB) {
		t.Fatalf("Run error = %v, want both stop errors", err)
	}
	want := []string{"start a", "start b", "start c", "stop c", "stop b", "stop a"}
	if got := rec.list(); !slices.Equal(got, want) {
		t.Fatalf("calls = %q, want %q", got, want)
	}
}

func TestRunServeErrorStillStops(t *testing.T) {
	rec := &recorder{}
	serveErr := errors.New("listen failed")
	l := New()
	l.Add("a", &comp{name: "a", rec: rec})

	err := l.Run(t.Context(), func(context.Context) error { return serveErr })
	if !errors.Is(err, serveErr) {
		t.Fatalf("Run error = %v, want %v", err, serveErr)
	}
	if got := rec.list(); !slices.Contains(got, "stop a") {
		t.Fatalf("calls = %q, want stop a", got)
	}
}

func TestRunCancelledContextIsCleanShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	l := New()
	l.Add("a", &comp{name: "a", rec: &recorder{}})

	err := l.Run(ctx, func(ctx context.Context) error {
		cancel()
		<-ctx.Done()
		return ctx.Err()
	})
	if err != nil {
		t.Fatalf("Run error = %v, want nil", err)
	}
}

func TestStopGetsUncancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	var stopCtxErr error
	l := New()
	l.Add("a", stopFunc(func(ctx context.Context) error {
		stopCtxErr = ctx.Err()
		return nil
	}))

	_ = l.Run(ctx, func(context.Context) error { cancel(); return nil })
	if stopCtxErr != nil {
		t.Fatalf("Stop context error = %v, want nil", stopCtxErr)
	}
}

type stopFunc func(context.Context) error

func (f stopFunc) Stop(ctx context.Context) error { return f(ctx) }

func TestStopTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &recorder{}
		l := New()
		l.Add("fast", &comp{name: "fast", rec: rec})
		l.Add("slow", &comp{name: "slow", rec: rec, stopWait: true})

		begin := time.Now()
		err := l.Run(t.Context(), noServe, WithStopTimeout(5*time.Second))
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Run error = %v, want deadline exceeded", err)
		}
		if elapsed := time.Since(begin); elapsed != 5*time.Second {
			t.Errorf("stop took %v, want 5s", elapsed)
		}
		// The fast component is still stopped after the slow one timed out.
		if got := rec.list(); !slices.Contains(got, "stop fast") {
			t.Errorf("calls = %q, want stop fast", got)
		}
	})
}

func TestRunTwice(t *testing.T) {
	l := New()
	if err := l.Run(t.Context(), noServe); err != nil {
		t.Fatalf("first Run: %v", err)
	}
	if err := l.Run(t.Context(), noServe); !errors.Is(err, ErrAlreadyRun) {
		t.Fatalf("second Run error = %v, want ErrAlreadyRun", err)
	}
}

func TestAddPanics(t *testing.T) {
	tests := []struct {
		name  string
		setup func(l *Lifecycle)
		want  string
	}{
		{"empty name", func(l *Lifecycle) { l.Add("", struct{}{}) }, "name is empty"},
		{"nil component", func(l *Lifecycle) { l.Add("a", nil) }, `"a" is nil`},
		{"duplicate", func(l *Lifecycle) { l.Add("a", 1); l.Add("a", 2) }, `"a" added twice`},
		{"after run", func(l *Lifecycle) {
			_ = l.Run(context.Background(), noServe)
			l.Add("a", 1)
		}, "after the lifecycle started"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := panicMessage(func() { tt.setup(New()) })
			if !strings.Contains(msg, tt.want) {
				t.Fatalf("panic = %q, want it to contain %q", msg, tt.want)
			}
		})
	}
}

func TestComponentsIsACopy(t *testing.T) {
	l := New()
	l.Add("a", 1)
	got := l.Components()
	got[0].Name = "changed"
	if l.Components()[0].Name != "a" {
		t.Fatal("Components returned the internal slice")
	}
}

type pool struct{ dsn string }

func TestRegistry(t *testing.T) {
	l := New()
	p := &pool{dsn: "x"}
	l.Provide(p)
	l.Provide[io.Writer](&strings.Builder{})

	if got := l.Need[*pool](); got != p {
		t.Fatalf("Need[*pool] = %p, want %p", got, p)
	}
	if _, ok := l.Lookup[io.Writer](); !ok {
		t.Fatal("Lookup[io.Writer] not found")
	}
	if _, ok := l.Lookup[io.Reader](); ok {
		t.Fatal("Lookup[io.Reader] found a value that was never provided")
	}
	// Same underlying type, different named type: distinct keys.
	type otherPool pool
	if _, ok := l.Lookup[*otherPool](); ok {
		t.Fatal("Lookup[*otherPool] collided with *pool")
	}
}

func TestRegistryPanics(t *testing.T) {
	tests := []struct {
		name  string
		setup func(l *Lifecycle)
		want  string
	}{
		{"need missing", func(l *Lifecycle) { l.Need[*pool]() }, "no value of type *app.pool"},
		{"need missing interface", func(l *Lifecycle) { l.Need[io.Reader]() }, "no value of type io.Reader"},
		{"provide twice", func(l *Lifecycle) { l.Provide(&pool{}); l.Provide(&pool{}) }, "already provided"},
		{"provide after run", func(l *Lifecycle) {
			_ = l.Run(context.Background(), noServe)
			l.Provide(&pool{})
		}, "after the lifecycle started"},
		{"need after run", func(l *Lifecycle) {
			l.Provide(&pool{})
			_ = l.Run(context.Background(), noServe)
			l.Need[*pool]()
		}, "after the lifecycle started"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg := panicMessage(func() { tt.setup(New()) })
			if !strings.Contains(msg, tt.want) {
				t.Fatalf("panic = %q, want it to contain %q", msg, tt.want)
			}
		})
	}
}

func TestConcurrentWiring(t *testing.T) {
	l := New()
	var wg sync.WaitGroup
	for i := range 50 {
		wg.Go(func() {
			l.Add(string(rune('A'+i%26))+string(rune('a'+i/26)), i)
			_ = l.Components()
			_, _ = l.Lookup[*pool]()
		})
	}
	wg.Wait()
	if n := len(l.Components()); n != 50 {
		t.Fatalf("len(Components) = %d, want 50", n)
	}
}

func panicMessage(f func()) (msg string) {
	defer func() {
		r := recover()
		if r == nil {
			msg = "<no panic>"
			return
		}
		if err, ok := r.(error); ok {
			msg = err.Error()
			return
		}
		msg = "non-error panic"
	}()
	f()
	return
}
