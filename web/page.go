package web

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"strings"
)

// View renders HTML. templ components satisfy it as they are; html/template
// can be adapted with [ViewFunc].
//
// A View returned by a page handler that also implements http.Handler,
// such as a download of files.Store, is served by its ServeHTTP: it
// writes its own status, headers and body, without the layout. Headers
// set with SetHeader are applied first.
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

// WithStatus returns v answered with status instead of 200, such as 422
// for a form shown again with its errors.
//
//	return web.WithStatus(web.Template(templates, "form", data), http.StatusUnprocessableEntity), nil
func WithStatus(v View, status int) View { return statusView{v, status} }

type statusView struct {
	View
	status int
}

func (s statusView) StatusCode() int { return s.status }

// redirect is the view returned by [Redirect].
type redirect struct{ url string }

func (redirect) Render(context.Context, io.Writer) error { return nil }

// Redirect returns a view that sends the browser to url: HX-Redirect for
// htmx requests, 303 See Other otherwise. url must be a local path ("/..."),
// which rules out open redirects; anything else is a server error.
//
// An [ErrorView] may return it too, to send a 401 to the login page for
// instance. The redirect then carries none of the error's headers (such as
// WWW-Authenticate), and a URL off the site is logged and answered with
// the error's status and [DefaultErrorView].
func Redirect(url string) View { return redirect{url} }

func localPath(u string) bool {
	return strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") && !strings.HasPrefix(u, "/\\") &&
		!strings.ContainsAny(u, "\r\n")
}

// TriggerJSON builds an HX-Trigger value carrying event details, to pass to
// [SetHeader] with the key "HX-Trigger".
func TriggerJSON(events map[string]any) (string, error) {
	b, err := json.Marshal(events, json.Deterministic(true))
	return string(b), err
}
