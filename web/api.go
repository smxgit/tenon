package web

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
)

// Binder fills a handler input from the request. Bind methods are written
// by hand or generated; they must not use reflection.
type Binder interface {
	Bind(r *http.Request) error
}

// NoInput is the input of handlers that read nothing from the request.
type NoInput struct{}

// Bind does nothing.
func (*NoInput) Bind(*http.Request) error { return nil }

// StatusCoder lets a handler output choose its status code (200 otherwise).
type StatusCoder interface {
	StatusCode() int
}

// NoContent is an output that sends 204 with no body.
type NoContent struct{}

// StatusCode returns 204.
func (NoContent) StatusCode() int { return http.StatusNoContent }

// Created wraps a value sent with status 201.
type Created[T any] struct {
	Value T
}

// StatusCode returns 201.
func (Created[T]) StatusCode() int { return http.StatusCreated }

// MarshalJSON encodes the wrapped value.
func (c Created[T]) MarshalJSON() ([]byte, error) { return json.Marshal(c.Value) }

// APIGroup registers JSON routes. Errors are sent as
// application/problem+json (RFC 9457).
type APIGroup struct {
	router *Router
	prefix string
	cfg    routeConfig
}

// API returns a group of JSON routes under prefix.
func (r *Router) API(prefix string, opts ...Option) *APIGroup {
	g := &APIGroup{router: r, prefix: prefix}
	g.cfg = routeConfig{onError: g.writeError}.with(opts)
	r.addFallback(prefix, g.writeError)
	return g
}

// Group returns a sub-group under prefix that inherits g's options.
func (g *APIGroup) Group(prefix string, opts ...Option) *APIGroup {
	sub := &APIGroup{router: g.router, prefix: joinPattern(g.prefix, prefix)}
	sub.cfg = g.cfg.with(opts)
	sub.cfg.onError = sub.writeError
	return sub
}

func (g *APIGroup) writeError(w http.ResponseWriter, r *http.Request, err error) {
	writeProblem(w, r, g.router.log, err)
}

// Handle registers a plain handler. Its errors are its own business.
func (g *APIGroup) Handle(method, pattern string, h http.Handler, opts ...Option) {
	g.router.register(method, joinPattern(g.prefix, pattern), g.cfg.with(opts), h)
}

// GET registers a typed handler for GET requests. In and Out are inferred
// from h.
func (g *APIGroup) GET[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	apiRoute[In, PIn](g, http.MethodGet, pattern, h, opts)
}

// POST registers a typed handler for POST requests.
func (g *APIGroup) POST[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	apiRoute[In, PIn](g, http.MethodPost, pattern, h, opts)
}

// PUT registers a typed handler for PUT requests.
func (g *APIGroup) PUT[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	apiRoute[In, PIn](g, http.MethodPut, pattern, h, opts)
}

// PATCH registers a typed handler for PATCH requests.
func (g *APIGroup) PATCH[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	apiRoute[In, PIn](g, http.MethodPatch, pattern, h, opts)
}

// DELETE registers a typed handler for DELETE requests.
func (g *APIGroup) DELETE[In any, PIn interface {
	*In
	Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...Option) {
	apiRoute[In, PIn](g, http.MethodDelete, pattern, h, opts)
}

func apiRoute[In any, PIn interface {
	*In
	Binder
}, Out any](g *APIGroup, method, pattern string, h func(context.Context, In) (Out, error), opts []Option) {
	log := g.router.log
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f := newFrame[In](r, false, false)
		if err := bindInput(PIn(&f.in), r); err != nil {
			g.writeError(w, r, err)
			return
		}
		st := &f.requestState
		out, err := h(st, f.in)
		if err != nil {
			g.writeError(w, r, err)
			return
		}
		status := http.StatusOK
		boxed := any(out) // box once for both uses
		if sc, ok := boxed.(StatusCoder); ok {
			status = sc.StatusCode()
		}
		st.applyHeaders(w)
		if status == http.StatusNoContent {
			w.WriteHeader(status)
			return
		}
		body, err := json.Marshal(boxed)
		if err != nil {
			g.writeError(w, r, fmt.Errorf("web: encode response: %w", err))
			return
		}
		hdr := w.Header()
		hdr.Set("Content-Type", "application/json")
		hdr.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(status)
		if _, err := w.Write(append(body, '\n')); err != nil {
			log.LogAttrs(r.Context(), slog.LevelDebug, "write response", slog.String("error", err.Error()))
		}
	})
	g.router.register(method, joinPattern(g.prefix, pattern), g.cfg.with(opts), handler)
}

// bindInput runs Bind and normalizes its error: an *Error or a body-size
// error goes to the client as is, anything else becomes a 400 whose detail
// is logged at debug level only.
func bindInput(b Binder, r *http.Request) error {
	err := b.Bind(r)
	if err == nil {
		return nil
	}
	var e *Error
	var mbe *http.MaxBytesError
	if errors.As(err, &e) || errors.As(err, &mbe) {
		return err
	}
	return BadRequest("invalid request").WithCause(err)
}
