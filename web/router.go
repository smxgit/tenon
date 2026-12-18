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
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"
)

// DefaultMaxBodyBytes bounds request bodies when [RouterOptions] gives no
// limit.
const DefaultMaxBodyBytes = 1 << 20

// DefaultUploadTimeout is how long an upload route may take to read its
// request when [RouterOptions] gives no UploadTimeout.
const DefaultUploadTimeout = 5 * time.Minute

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
	// UploadTimeout is how long an upload route (an input with file fields,
	// or [MaxBody]) may take to read its request and write its response,
	// in place of the server's timeouts. If zero, DefaultUploadTimeout.
	UploadTimeout time.Duration
	// Favicon is the path of the favicon in the static files, such as
	// "icons/logo.svg". If empty: favicon.svg, .ico or .png when present,
	// else Tenon's own.
	Favicon string
}

// Router dispatches requests to routes registered on its groups. It is an
// http.Handler. Register every route before serving the first request.
type Router struct {
	mux     *http.ServeMux
	log     *slog.Logger
	maxBody int64
	upload  time.Duration

	mu     sync.Mutex
	global []Middleware
	routes []Route
	// defaults are the options every route starts from: Access, Layout and
	// ErrorView set them.
	defaults routeConfig
	// kinds records the format of each route, for unmatched requests.
	kinds []kindEntry
	// assets are the static file sets, for Asset and Head.
	assets []*Assets
	// favicon is the configured favicon, a path in the static files.
	favicon string
	// pages is set once an HTML route exists: the router then serves htmx.
	pages bool
	// extensions are the htmx extensions modules asked for.
	extensions []string
	once       sync.Once
	handler    http.Handler
	serving    bool
}

// NewRouter returns an empty router.
func NewRouter(opts RouterOptions) *Router {
	r := &Router{mux: http.NewServeMux(), log: opts.Logger, maxBody: opts.MaxBodyBytes, upload: opts.UploadTimeout, favicon: opts.Favicon}
	r.defaults.errorView = DefaultErrorView
	if r.log == nil {
		r.log = slog.Default()
	}
	if r.maxBody == 0 {
		r.maxBody = DefaultMaxBodyBytes
	}
	if r.upload <= 0 {
		r.upload = DefaultUploadTimeout
	}
	return r
}

// Route describes a registered route, for route tables and the Dev UI.
type Route struct {
	Method  string
	Pattern string
	// Access is "public" or the description of the access rule.
	Access string
	// ReflectJSON is set when the response is encoded by encoding/json/v2
	// with reflection, because tenon generate wrote no codec for its type.
	ReflectJSON bool
	// Input and Output are the Go types of a typed handler, "" for a
	// plain http.Handler.
	Input, Output string
	// HTML is set on routes that answer HTML pages.
	HTML bool

	doc *routeDoc // nil unless a typed JSON route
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
		r.mux.Handle(http.MethodGet+" "+HTMXPath(), r.limit(htmxAsset(), r.maxBody))
		r.routes = append(r.routes, Route{Method: http.MethodGet, Pattern: HTMXPath(), Access: "public"})
		for _, n := range r.extensions {
			ext := extension(n)
			r.mux.Handle(http.MethodGet+" "+ext.path, r.limit(ext, r.maxBody))
			r.routes = append(r.routes, Route{Method: http.MethodGet, Pattern: ext.path, Access: "public"})
		}
		fav := defaultFavicon()
		r.mux.Handle(http.MethodGet+" "+fav.path, r.limit(fav, r.maxBody))
		r.mux.Handle(http.MethodGet+" /favicon.ico", r.limit(http.HandlerFunc(r.serveFavicon), r.maxBody))
	}
	r.registerFallback()
	var h http.Handler = r.mux
	h = r.recoverer(h)
	for _, m := range slices.Backward(r.global) {
		h = m(h)
	}
	r.handler = h
}

// recoverer turns a panic in a handler into a logged 500 response; once
// the response started, it logs and cuts the connection instead, so that
// the client sees a truncated response, not one that looks complete.
// http.ErrAbortHandler keeps its meaning.
func (r *Router) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		w := &startedWriter{ResponseWriter: rw}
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
			if w.started {
				// A writer below that only held the start back can
				// still give way to the 500.
				c := heldBack(rw)
				if c == nil || c.committed() {
					panic(http.ErrAbortHandler)
				}
				c.discard()
			}
			http.Error(w, "internal error", http.StatusInternalServerError)
		}()
		next.ServeHTTP(w, req)
	})
}

// holder is a writer that may hold the start of a response back, such as
// that of Compression.
type holder interface {
	committed() bool // the status went out
	discard()        // drop what is held back
}

// heldBack returns the holder in the Unwrap chain of w, or nil.
func heldBack(w http.ResponseWriter) holder {
	for {
		if h, ok := w.(holder); ok {
			return h
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return nil
		}
		w = u.Unwrap()
	}
}

// startedWriter records whether the response started.
type startedWriter struct {
	http.ResponseWriter
	started bool
}

func (w *startedWriter) WriteHeader(code int) {
	if code >= 200 {
		w.started = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *startedWriter) Write(p []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(p)
}

func (w *startedWriter) Flush() {
	w.started = true
	http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap gives http.ResponseController the connection's writer.
func (w *startedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// register adds a route. It panics on a missing access rule, an invalid
// pattern, a path under /_tenon (the Dev UI's) or a registration after
// serving started.
func (r *Router) register(method, pattern string, cfg routeConfig, h http.Handler, kind routeKind) {
	if pattern == "/_tenon" || strings.HasPrefix(pattern, "/_tenon/") {
		panic(fmt.Sprintf("web: route %s %s: /_tenon is reserved for the Dev UI of tenon dev", method, pattern))
	}
	if !cfg.accessSet {
		panic(fmt.Sprintf("web: route %s %s declares no access rule: add web.Public() or web.Require(rule)", method, pattern))
	}
	if cfg.upload {
		h = r.extendDeadlines(h)
	}
	if cfg.rule != nil {
		h = authorize(cfg.rule, cfg.onError, h)
	}
	for _, m := range slices.Backward(cfg.mw) {
		h = m(h)
	}
	h = r.limit(h, cmp.Or(cfg.maxBody, r.maxBody))
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.serving {
		panic(fmt.Sprintf("web: route %s %s registered after the router started serving", method, pattern))
	}
	r.mux.Handle(method+" "+pattern, h)
	r.kinds = append(r.kinds, kindEntry{prefix: literalPrefix(pattern), kind: kind, onError: cfg.onError})
	if kind == kindHTML {
		r.pages = true
	}
	access := "public"
	if cfg.rule != nil {
		access = cfg.rule.String()
	}
	rt := Route{Method: method, Pattern: pattern, Access: access, ReflectJSON: cfg.reflectJSON,
		Input: cfg.input, Output: cfg.output, HTML: kind == kindHTML}
	if cfg.typed && kind == kindJSON {
		rt.doc = &cfg.doc
	}
	r.routes = append(r.routes, rt)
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
	// reflectJSON is set on a route whose JSON response has no codec.
	reflectJSON bool
	// maxBody is the route's body limit, 0 for the router's.
	maxBody int64
	// upload is set on a route that takes files or sets MaxBody: it gets
	// the upload timeout.
	upload bool
	// typed is set by typed handlers, with what describes them.
	typed         bool
	input, output string
	doc           routeDoc
}

// routeDoc is what the OpenAPI document says of a typed JSON route.
type routeDoc struct {
	in     *InputSchema
	out    *Schema
	status int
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

// MaxBody sets the body limit of a route, or of every route of a group,
// to n bytes, in place of server.max-body-bytes and of what its input's
// file fields declare. The route also gets server.upload-timeout. It is
// meant for handlers that read a large body themselves. The router
// removes the temporary files of a multipart form parsed on the request
// it hands the route; a route middleware that copies the request
// (r.WithContext) must remove those of its copy itself.
func MaxBody(n int64) Option {
	if n <= 0 {
		panic("web: MaxBody needs a positive size")
	}
	return optionFunc(func(c *routeConfig) { c.maxBody, c.upload = n, true })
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
	router *Router
	htmx   bool // sent by htmx
	frag   bool // render without the layout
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

func newFrame[In any](rt *Router, r *http.Request, htmx, frag bool) *frame[In] {
	return &frame[In]{requestState: requestState{Context: r.Context(), r: r, router: rt, htmx: htmx, frag: frag}}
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

// fallback answers 405 with an Allow header when another method matches the
// path, and 404 otherwise.

type kindEntry struct {
	prefix  string
	kind    routeKind
	onError func(http.ResponseWriter, *http.Request, error)
}

// registerFallback catches requests that no route matches. The caller
// holds r.mu.
func (r *Router) registerFallback() {
	if len(r.kinds) == 0 {
		return
	}
	r.mux.Handle("/", r.limit(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		onError := r.closest(req).onError
		if onError == nil {
			onError = r.writeJSONError
		}
		var allowed []string
		for _, m := range fallbackMethods {
			probe := *req
			probe.Method = m
			if _, pattern := r.mux.Handler(&probe); pattern != "" && pattern != "/" {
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
	}), r.maxBody))
}

// limit bounds the request body of h to n bytes; a negative n leaves it
// unbounded, a deliberate choice of RouterOptions.MaxBodyBytes. Like
// http.MaxBytesHandler, it hands h a copy of the request; net/http only
// removes the temporary files of a multipart form parsed on its own
// request, so limit removes those of the copy once h returns.
func (r *Router) limit(h http.Handler, n int64) http.Handler {
	if n < 0 {
		return h
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r2 := *req
		r2.Body = http.MaxBytesReader(w, req.Body, n)
		defer removeForm(&r2)
		h.ServeHTTP(w, &r2)
	})
}

// extendDeadlines gives an upload route UploadTimeout to read its request
// and write its response, in place of the server's timeouts. It runs
// after the access rule, so an unauthorized client keeps the short ones.
func (r *Router) extendDeadlines(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		rc := http.NewResponseController(w)
		until := time.Now().Add(r.upload)
		_ = rc.SetReadDeadline(until) // http.ErrNotSupported: nothing to extend
		_ = rc.SetWriteDeadline(until)
		h.ServeHTTP(w, req)
	})
}

// closest picks the route whose literal prefix shares the most leading
// path segments with the request, so that an unmatched request gets the
// error format (and layout) of its neighbours. Ties go to HTML unless the
// client asks for JSON.
func (r *Router) closest(req *http.Request) kindEntry {
	best, pick := -1, kindEntry{}
	wantsJSON := strings.Contains(req.Header.Get("Accept"), "application/json")
	for _, e := range r.kinds {
		n := commonSegments(e.prefix, req.URL.Path)
		if n > best || n == best && (e.kind == kindHTML) != wantsJSON && (pick.kind == kindHTML) == wantsJSON {
			best, pick = n, e
		}
	}
	return pick
}

// commonSegments counts the leading path segments a and b share.
func commonSegments(a, b string) int {
	as := strings.Split(strings.Trim(a, "/"), "/")
	bs := strings.Split(strings.Trim(b, "/"), "/")
	n := 0
	for n < len(as) && n < len(bs) && as[n] != "" && as[n] == bs[n] {
		n++
	}
	return n
}

// Root is the group of routes declared on the router itself.
func (r *Router) Root() *Group { return &Group{router: r} }

// Group returns a group of routes under prefix with shared options.
func (r *Router) Group(prefix string, opts ...Option) *Group { return r.Root().Group(prefix, opts...) }

// Handle registers a plain http.Handler; see [Group.Handle].
func (r *Router) Handle(method, pattern string, h http.Handler, opts ...Option) {
	r.Root().Handle(method, pattern, h, opts...)
}

// Page registers a fixed view at pattern; see [Group.Page].
func (r *Router) Page(pattern string, v View, opts ...Option) { r.Root().Page(pattern, v, opts...) }

// GET registers a typed handler; see [Group.GET].
func (r *Router) GET[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	route[In, PIn](r.Root(), http.MethodGet, pattern, h, opts)
}

// POST registers a typed handler; see [Group.GET].
func (r *Router) POST[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	route[In, PIn](r.Root(), http.MethodPost, pattern, h, opts)
}

// PUT registers a typed handler; see [Group.GET].
func (r *Router) PUT[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	route[In, PIn](r.Root(), http.MethodPut, pattern, h, opts)
}

// PATCH registers a typed handler; see [Group.GET].
func (r *Router) PATCH[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	route[In, PIn](r.Root(), http.MethodPatch, pattern, h, opts)
}

// DELETE registers a typed handler; see [Group.GET].
func (r *Router) DELETE[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	route[In, PIn](r.Root(), http.MethodDelete, pattern, h, opts)
}

// Access sets the access rule of every route that does not declare its
// own: Public(), or Require(rule). Without it, each route or group must
// declare one (default deny). Call it before declaring routes.
func (r *Router) Access(o Option) { r.setDefault("Access", o) }

// ErrorView sets the default view for errors of HTML routes.
func (r *Router) ErrorView(f ErrorViewFunc) { r.setDefault("ErrorView", ErrorView(f)) }

// SetLayout sets the default layout of HTML routes.
func (r *Router) SetLayout(layout func(View) View) { r.setDefault("Layout", Layout(layout)) }

func (r *Router) setDefault(name string, o Option) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.routes) > 0 {
		panic("web: call " + name + " before declaring routes")
	}
	r.defaults = r.defaults.with([]Option{o})
}

// LayoutOf adapts a layout written for another view type, such as a templ
// function func(templ.Component) templ.Component, to [Router.SetLayout]:
// components and views share the same Render method.
func LayoutOf[C View](layout func(C) C) func(View) View {
	return func(v View) View {
		if c, ok := v.(C); ok {
			return layout(c)
		}
		return v
	}
}
