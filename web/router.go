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

	mu     sync.Mutex
	global []Middleware
	routes []Route
	// fallbacks answers unmatched requests under each group prefix, in the
	// group's error format. The first group of a prefix wins.
	fallbacks map[string]func(http.ResponseWriter, *http.Request, error)
	// pages is set once a Page group exists: the router then serves htmx.
	pages   bool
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
	if r.pages {
		r.mux.Handle(http.MethodGet+" "+HTMXPath(), htmxAsset())
		r.routes = append(r.routes, Route{Method: http.MethodGet, Pattern: HTMXPath(), Access: "public"})
	}
	r.registerFallbacks()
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
	htmx   bool        // sent by htmx
	frag   bool        // render without the layout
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

// frame holds a typed handler's input next to its request state, so that
// both cost a single allocation.
type frame[In any] struct {
	requestState
	in In
}

func newFrame[In any](r *http.Request, htmx, frag bool) *frame[In] {
	return &frame[In]{requestState: requestState{Context: r.Context(), r: r, htmx: htmx, frag: frag}}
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

// fallbackMethods are the methods probed to build the Allow header of a 405.
var fallbackMethods = []string{
	http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
	http.MethodPatch, http.MethodDelete, http.MethodOptions,
}

// addFallback records the error writer of the first group on prefix.
func (r *Router) addFallback(prefix string, onError func(http.ResponseWriter, *http.Request, error)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.serving {
		panic("web: group created after the router started serving")
	}
	key := strings.TrimSuffix(prefix, "/")
	if r.fallbacks == nil {
		r.fallbacks = make(map[string]func(http.ResponseWriter, *http.Request, error))
	}
	if _, ok := r.fallbacks[key]; !ok {
		r.fallbacks[key] = onError
	}
}

// registerFallbacks registers, for each group prefix P, method-less
// patterns P and P/ that catch requests no route matched. ServeMux prefers
// any more specific route, so they only see unmatched requests. The caller
// holds r.mu.
func (r *Router) registerFallbacks() {
	own := make(map[string]bool)
	for key := range r.fallbacks {
		if key == "" {
			own["/"] = true
		} else {
			own[key] = true
			own[key+"/"] = true
		}
	}
	for key, onError := range r.fallbacks {
		h := r.fallback(own, onError)
		if key == "" {
			r.mux.Handle("/", h)
			continue
		}
		r.mux.Handle(key, h)
		r.mux.Handle(key+"/", h)
	}
}

// fallback answers 405 with an Allow header when another method matches the
// path, and 404 otherwise.
func (r *Router) fallback(own map[string]bool, onError func(http.ResponseWriter, *http.Request, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		var allowed []string
		for _, m := range fallbackMethods {
			probe := *req
			probe.Method = m
			if _, pattern := r.mux.Handler(&probe); pattern != "" && !own[pattern] {
				allowed = append(allowed, m)
			}
		}
		if len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			onError(w, req, NewError(http.StatusMethodNotAllowed, "method_not_allowed",
				"method "+req.Method+" is not allowed on this resource"))
			return
		}
		onError(w, req, NotFound("no resource at this path"))
	})
}
