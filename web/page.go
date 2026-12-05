package web

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// View renders HTML. templ components satisfy it as they are; html/template
// can be adapted with [ViewFunc].
type View interface {
	Render(ctx context.Context, w io.Writer) error
}

// ViewFunc adapts a function to [View].
type ViewFunc func(ctx context.Context, w io.Writer) error

// Render calls f.
func (f ViewFunc) Render(ctx context.Context, w io.Writer) error { return f(ctx, w) }

// Layout wraps the views of a Page group in a full page, except for htmx
// requests that target part of the page, which get the fragment alone.
// htmx 4 marks body-level swaps, hx-select and boosted links with
// HX-Request-Type: full; those get the full page.
func Layout(layout func(content View) View) Option {
	return optionFunc(func(c *routeConfig) { c.layout = layout })
}

// ErrorView sets the view used for errors in a Page group. The default is
// [DefaultErrorView].
func ErrorView(f ErrorViewFunc) Option {
	return optionFunc(func(c *routeConfig) { c.errorView = f })
}

// IsHTMX reports whether the request behind a typed handler's context was
// sent by htmx (HX-Request: true).
func IsHTMX(ctx context.Context) bool {
	st := stateFrom(ctx)
	return st != nil && st.htmx
}

// Trigger asks htmx to fire event on the client once the response arrives
// (HX-Trigger). It can be called several times.
func Trigger(ctx context.Context, event string) {
	st := stateFrom(ctx)
	if st == nil {
		panic("web: Trigger called outside a typed handler")
	}
	if st.header == nil {
		st.header = make(http.Header)
	}
	if prev := st.header.Get("HX-Trigger"); prev != "" {
		event = prev + ", " + event
	}
	st.header.Set("HX-Trigger", event)
}

// Retarget makes htmx swap the response into the element matching selector
// (HX-Retarget).
func Retarget(ctx context.Context, selector string) {
	SetHeader(ctx, "HX-Retarget", selector)
}

// redirect is the view returned by [Redirect].
type redirect struct{ url string }

func (redirect) Render(context.Context, io.Writer) error { return nil }

// Redirect returns a view that sends the browser to url: HX-Redirect for
// htmx requests, 303 See Other otherwise. url must be a local path ("/..."),
// which rules out open redirects; anything else is a server error.
func Redirect(url string) View { return redirect{url} }

func localPath(u string) bool {
	return strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") && !strings.HasPrefix(u, "/\\") &&
		!strings.ContainsAny(u, "\r\n")
}

// PageGroup registers HTML routes. Responses vary on HX-Request: full pages
// for browsers, fragments for htmx.
type PageGroup struct {
	router *Router
	prefix string
	cfg    routeConfig
}

// Pages returns a group of HTML routes under prefix.
func (r *Router) Pages(prefix string, opts ...Option) *PageGroup {
	r.mu.Lock()
	r.pages = true
	r.mu.Unlock()
	g := &PageGroup{router: r, prefix: prefix}
	g.cfg = routeConfig{errorView: DefaultErrorView}.with(opts)
	g.cfg.onError = g.errorHandler(g.cfg)
	r.addFallback(prefix, g.cfg.onError)
	return g
}

// Group returns a sub-group under prefix that inherits g's options.
func (g *PageGroup) Group(prefix string, opts ...Option) *PageGroup {
	sub := &PageGroup{router: g.router, prefix: joinPattern(g.prefix, prefix)}
	sub.cfg = g.cfg.with(opts)
	sub.cfg.onError = sub.errorHandler(sub.cfg)
	return sub
}

// Handle registers a plain handler.
func (g *PageGroup) Handle(method, pattern string, h http.Handler, opts ...Option) {
	g.router.register(method, joinPattern(g.prefix, pattern), g.cfg.with(opts), h)
}

// GET registers a typed handler for GET requests.
func (g *PageGroup) GET[In any, PIn interface {
	*In
	Binder
}](pattern string, h func(context.Context, In) (View, error), opts ...Option) {
	pageRoute[In, PIn](g, http.MethodGet, pattern, h, opts)
}

// POST registers a typed handler for POST requests.
func (g *PageGroup) POST[In any, PIn interface {
	*In
	Binder
}](pattern string, h func(context.Context, In) (View, error), opts ...Option) {
	pageRoute[In, PIn](g, http.MethodPost, pattern, h, opts)
}

// PUT registers a typed handler for PUT requests.
func (g *PageGroup) PUT[In any, PIn interface {
	*In
	Binder
}](pattern string, h func(context.Context, In) (View, error), opts ...Option) {
	pageRoute[In, PIn](g, http.MethodPut, pattern, h, opts)
}

// PATCH registers a typed handler for PATCH requests.
func (g *PageGroup) PATCH[In any, PIn interface {
	*In
	Binder
}](pattern string, h func(context.Context, In) (View, error), opts ...Option) {
	pageRoute[In, PIn](g, http.MethodPatch, pattern, h, opts)
}

// DELETE registers a typed handler for DELETE requests.
func (g *PageGroup) DELETE[In any, PIn interface {
	*In
	Binder
}](pattern string, h func(context.Context, In) (View, error), opts ...Option) {
	pageRoute[In, PIn](g, http.MethodDelete, pattern, h, opts)
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

func pageRoute[In any, PIn interface {
	*In
	Binder
}](g *PageGroup, method, pattern string, h func(context.Context, In) (View, error), opts []Option) {
	cfg := g.cfg.with(opts)
	onError := g.errorHandler(cfg)
	cfg.onError = onError
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Vary", "HX-Request")
		f := newFrame[In](r, isHTMX(r), wantsFragment(r))
		if err := bindInput(PIn(&f.in), r); err != nil {
			onError(w, r, err)
			return
		}
		st := &f.requestState
		ctx := context.Context(st)
		view, err := h(ctx, f.in)
		if err != nil {
			onError(w, r, err)
			return
		}
		if rd, ok := view.(redirect); ok {
			if !localPath(rd.url) {
				onError(w, r, fmt.Errorf("web: redirect to %q refused: not a local path", rd.url))
				return
			}
			st.applyHeaders(w)
			if st.htmx {
				w.Header().Set("HX-Redirect", rd.url)
				w.WriteHeader(http.StatusOK)
				return
			}
			http.Redirect(w, r, rd.url, http.StatusSeeOther)
			return
		}
		if view == nil {
			onError(w, r, fmt.Errorf("web: handler for %s %s returned a nil view", method, pattern))
			return
		}
		if cfg.layout != nil && !st.frag {
			view = cfg.layout(view)
		}
		var buf bytes.Buffer
		if err := view.Render(ctx, &buf); err != nil {
			onError(w, r, fmt.Errorf("web: render: %w", err))
			return
		}
		st.applyHeaders(w)
		writeHTML(w, http.StatusOK, buf.Bytes())
	})
	g.router.register(method, joinPattern(g.prefix, pattern), cfg, handler)
}

func writeHTML(w http.ResponseWriter, status int, body []byte) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// errorHandler renders errors with the group's error view, inside the
// layout for full-page requests.
func (g *PageGroup) errorHandler(cfg routeConfig) func(http.ResponseWriter, *http.Request, error) {
	log := g.router.log
	return func(w http.ResponseWriter, r *http.Request, err error) {
		e, failure := clientError(err)
		if failure {
			logFailure(log, r, err)
		}
		w.Header().Set("Vary", "HX-Request")
		view := cfg.errorView(e)
		if cfg.layout != nil && !wantsFragment(r) {
			view = cfg.layout(view)
		}
		var buf bytes.Buffer
		if rErr := view.Render(r.Context(), &buf); rErr != nil {
			logFailure(log, r, fmt.Errorf("web: render error view: %w", rErr))
			http.Error(w, http.StatusText(e.Status), e.Status)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeHTML(w, e.Status, buf.Bytes())
	}
}

// TriggerJSON builds an HX-Trigger value carrying event details, to pass to
// [SetHeader] with the key "HX-Trigger".
func TriggerJSON(events map[string]any) (string, error) {
	b, err := json.Marshal(events, json.Deterministic(true))
	return string(b), err
}
