// Package web is Tenon's HTTP layer: a router over http.ServeMux, Page
// groups that render views for browsers and htmx, API groups that speak
// JSON, typed handlers and a single error path.
//
// Every route must declare its access: [Public] or a [Rule] given with
// [Require], on the route or on its group. A route without one panics at
// registration, so that nothing is reachable by accident.
//
// Typed handlers are plain functions:
//
//	func (c *UserController) Get(ctx context.Context, in GetUser) (UserDTO, error)
//
// The input type implements [Binder] (by hand for now, generated later), so
// no reflection runs while serving a request.
package web

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
)

// DefaultMaxBodyBytes bounds request bodies when [RouterOptions] gives no
// limit.
const DefaultMaxBodyBytes = 1 << 20

// Middleware wraps a handler. Any func(http.Handler) http.Handler converts
// to it; it can be passed wherever an [Option] is expected.
type Middleware func(http.Handler) http.Handler

// RouterOptions configures [NewRouter].
type RouterOptions struct {
	// Logger receives server-side failures. If nil, slog.Default().
	Logger *slog.Logger
	// MaxBodyBytes bounds every request body. If zero, DefaultMaxBodyBytes.
	// A negative value removes the limit and must be a deliberate choice.
	MaxBodyBytes int64
}

// Router dispatches requests to routes registered on its groups. It is an
// http.Handler. Register every route before serving the first request.
type Router struct {
	mux     *http.ServeMux
	log     *slog.Logger
	maxBody int64

	mu      sync.Mutex
	global  []Middleware
	routes  []Route
	once    sync.Once
	handler http.Handler
	serving bool
}

// NewRouter returns an empty router.
func NewRouter(opts RouterOptions) *Router {
	r := &Router{mux: http.NewServeMux(), log: opts.Logger, maxBody: opts.MaxBodyBytes}
	if r.log == nil {
		r.log = slog.Default()
	}
	if r.maxBody == 0 {
		r.maxBody = DefaultMaxBodyBytes
	}
	return r
}

// Route describes a registered route, for route tables and the Dev UI.
type Route struct {
	Method  string
	Pattern string
	// Access is "public" or the description of the access rule.
	Access string
}

// Routes returns the registered routes, in registration order.
func (r *Router) Routes() []Route {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.routes)
}

// Use adds middlewares that wrap every request, routes and 404s included,
// in the order given. It panics once the router has served a request.
func (r *Router) Use(mw ...func(http.Handler) http.Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.serving {
		panic("web: Use called after the router started serving")
	}
	for _, m := range mw {
		r.global = append(r.global, m)
	}
}

// ServeHTTP limits the body size, recovers panics and dispatches.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.once.Do(r.build)
	r.handler.ServeHTTP(w, req)
}

func (r *Router) build() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.serving = true
	var h http.Handler = r.mux
	h = r.recoverer(h)
	if r.maxBody > 0 {
		h = http.MaxBytesHandler(h, r.maxBody)
	}
	for _, m := range slices.Backward(r.global) {
		h = m(h)
	}
	r.handler = h
}

// recoverer turns a panic in a handler into a logged 500 response.
// http.ErrAbortHandler keeps its meaning.
func (r *Router) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			r.log.LogAttrs(req.Context(), slog.LevelError, "panic serving request",
				slog.String("method", req.Method), slog.String("path", req.URL.Path),
				slog.Any("panic", v), slog.String("stack", string(debug.Stack())))
			http.Error(w, "internal error", http.StatusInternalServerError)
		}()
		next.ServeHTTP(w, req)
	})
}

// register adds a route. It panics on a missing access rule, an invalid
// pattern or a registration after serving started.
func (r *Router) register(method, pattern string, cfg routeConfig, h http.Handler) {
	if !cfg.accessSet {
		panic(fmt.Sprintf("web: route %s %s declares no access rule: add web.Public() or web.Require(rule)", method, pattern))
	}
	if cfg.rule != nil {
		h = authorize(cfg.rule, cfg.onError, h)
	}
	for _, m := range slices.Backward(cfg.mw) {
		h = m(h)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.serving {
		panic(fmt.Sprintf("web: route %s %s registered after the router started serving", method, pattern))
	}
	r.mux.Handle(method+" "+pattern, h)
	access := "public"
	if cfg.rule != nil {
		access = cfg.rule.String()
	}
	r.routes = append(r.routes, Route{Method: method, Pattern: pattern, Access: access})
}

// joinPattern joins a group prefix and a route pattern. A route pattern "/"
// is the prefix itself, not a subtree: use "/{path...}" for a subtree.
func joinPattern(prefix, pattern string) string {
	if !strings.HasPrefix(pattern, "/") {
		panic(fmt.Sprintf("web: pattern %q must start with /", pattern))
	}
	prefix = strings.TrimSuffix(prefix, "/")
	if pattern == "/" {
		if prefix == "" {
			return "/{$}"
		}
		return prefix
	}
	return prefix + pattern
}

// Rule decides whether a request may reach a route. Security starters
// implement it (roles, permissions); it runs before the handler.
type Rule interface {
	// Authorize returns nil to let the request through, or an error such
	// as [Unauthorized] or [Forbidden].
	Authorize(r *http.Request) error
	// String describes the rule in route tables, such as "role=admin".
	String() string
}

// authorize runs rule before h, and sends its error through onError.
func authorize(rule Rule, onError func(http.ResponseWriter, *http.Request, error), h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := rule.Authorize(r); err != nil {
			onError(w, r, err)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Option configures a group or a route: an access declaration, a
// [Middleware], or a group setting such as [Layout].
type Option interface {
	apply(*routeConfig)
}

type routeConfig struct {
	mw        []Middleware
	rule      Rule
	accessSet bool
	layout    func(View) View
	errorView ErrorViewFunc
	onError   func(http.ResponseWriter, *http.Request, error)
}

func (c routeConfig) with(opts []Option) routeConfig {
	c.mw = slices.Clone(c.mw)
	for _, o := range opts {
		o.apply(&c)
	}
	return c
}

func (m Middleware) apply(c *routeConfig) { c.mw = append(c.mw, m) }

type optionFunc func(*routeConfig)

func (f optionFunc) apply(c *routeConfig) { f(c) }

// Public declares that a route, or every route of a group, is reachable
// without authentication.
func Public() Option {
	return optionFunc(func(c *routeConfig) { c.rule, c.accessSet = nil, true })
}

// Require restricts a route, or every route of a group, to requests that
// rule authorizes.
func Require(rule Rule) Option {
	if rule == nil {
		panic("web: Require(nil)")
	}
	return optionFunc(func(c *routeConfig) { c.rule, c.accessSet = rule, true })
}

// requestState is stored once in each typed handler's context.
// It is itself the handler context: embedding the request context saves the
// allocation of a separate context.WithValue.
type requestState struct {
	context.Context
	r      *http.Request
	header http.Header // headers to add to the response
	htmx   bool
}

type stateKey struct{}

// Value returns the state itself for stateKey and defers to the request
// context otherwise.
func (st *requestState) Value(key any) any {
	if key == (stateKey{}) {
		return st
	}
	return st.Context.Value(key)
}

func withState(r *http.Request, htmx bool) (context.Context, *requestState) {
	st := &requestState{Context: r.Context(), r: r, htmx: htmx}
	return st, st
}

func stateFrom(ctx context.Context) *requestState {
	st, _ := ctx.Value(stateKey{}).(*requestState)
	return st
}

// Request returns the request behind a typed handler's context, or nil
// outside one. Prefer reading inputs in Bind; this is an escape hatch for
// cookies and the like.
func Request(ctx context.Context) *http.Request {
	if st := stateFrom(ctx); st != nil {
		return st.r
	}
	return nil
}

// SetHeader sets a response header from a typed handler.
func SetHeader(ctx context.Context, key, value string) {
	st := stateFrom(ctx)
	if st == nil {
		panic("web: SetHeader called outside a typed handler")
	}
	if st.header == nil {
		st.header = make(http.Header)
	}
	st.header.Set(key, value)
}

func (st *requestState) applyHeaders(w http.ResponseWriter) {
	maps.Copy(w.Header(), st.header)
}
