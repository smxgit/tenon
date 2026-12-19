package web

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/smxgit/tenon/observe"
)

// Error is an error meant for the client. Its Message and Fields are sent
// as is; its cause is logged, never sent. Any other error returned by a
// handler becomes a generic 500 response.
type Error struct {
	// Status is the HTTP status code.
	Status int
	// Code is a stable, machine-readable identifier such as "not_found".
	Code string
	// Message is a human-readable explanation, safe to show to the client.
	Message string
	// Fields maps invalid input fields to their problem.
	Fields map[string]string
	cause  error
	header http.Header
}

// Error returns the message, with the cause when there is one.
func (e *Error) Error() string {
	msg := fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message)
	if e.cause != nil {
		msg += ": " + e.cause.Error()
	}
	return msg
}

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.cause }

// WithCause returns a copy of e that records cause for the logs.
func (e *Error) WithCause(cause error) *Error {
	c := *e
	c.cause = cause
	return &c
}

// WithHeader returns a copy of e that adds a response header, such as
// Retry-After on a 429.
func (e *Error) WithHeader(key, value string) *Error {
	c := *e
	c.header = c.header.Clone()
	if c.header == nil {
		c.header = http.Header{}
	}
	c.header.Set(key, value)
	return &c
}

// applyHeader copies the headers of e to w.
func (e *Error) applyHeader(w http.ResponseWriter) {
	for k, v := range e.header {
		w.Header()[k] = v
	}
}

// TooManyRequests is a 429 error; retryAfter, when positive, goes in the
// Retry-After header (rounded up to the second).
func TooManyRequests(message string, retryAfter time.Duration) *Error {
	e := NewError(http.StatusTooManyRequests, "too_many_requests", message)
	if retryAfter > 0 {
		e = e.WithHeader("Retry-After", strconv.Itoa(int((retryAfter+time.Second-1)/time.Second)))
	}
	return e
}

// NewError returns an error with the given status, code and message.
func NewError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

// BadRequest is a 400 error.
func BadRequest(message string) *Error {
	return NewError(http.StatusBadRequest, "bad_request", message)
}

// Unauthorized is a 401 error: the client must authenticate.
func Unauthorized(message string) *Error {
	return NewError(http.StatusUnauthorized, "unauthorized", message)
}

// Forbidden is a 403 error: the client is authenticated but not allowed.
func Forbidden(message string) *Error {
	return NewError(http.StatusForbidden, "forbidden", message)
}

// NotFound is a 404 error.
func NotFound(message string) *Error {
	return NewError(http.StatusNotFound, "not_found", message)
}

// Conflict is a 409 error, for instance a duplicate unique value.
func Conflict(message string) *Error {
	return NewError(http.StatusConflict, "conflict", message)
}

// Invalid is a 422 error listing invalid fields and their problem.
func Invalid(fields map[string]string) *Error {
	e := NewError(http.StatusUnprocessableEntity, "invalid", "the request has invalid fields")
	e.Fields = fields
	return e
}

// errNoRows is the 404 of a missing row.
var errNoRows = NotFound("not found")

// internalError is what the client sees for any unexpected error.
var internalError = NewError(http.StatusInternalServerError, "internal", "internal error")

// clientError turns any error into the error sent to the client, and
// reports whether it must be logged as a server failure. A query that found
// no row (sql.ErrNoRows, which data.ErrNotFound is) is a 404: handlers can
// return what a repository's FindByID returns.
func clientError(err error) (*Error, bool) {
	if e, ok := errors.AsType[*Error](err); ok {
		return e, e.Status >= 500
	}
	if errors.Is(err, sql.ErrNoRows) {
		return errNoRows, false
	}
	if mbe, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return NewError(http.StatusRequestEntityTooLarge, "too_large",
			fmt.Sprintf("the request body is larger than %d bytes", mbe.Limit)), false
	}
	return internalError, true
}

// problem is an RFC 9457 problem details document.
type problem struct {
	Type      string       `json:"type"`
	Title     string       `json:"title"`
	Status    int          `json:"status"`
	Detail    string       `json:"detail,omitempty"`
	Code      string       `json:"code,omitempty"`
	RequestID string       `json:"request_id,omitempty"`
	Errors    []fieldError `json:"errors,omitempty"`
}

type fieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func sortedFields(fields map[string]string) []fieldError {
	out := make([]fieldError, 0, len(fields))
	for f, m := range fields {
		out = append(out, fieldError{f, m})
	}
	slices.SortFunc(out, func(a, b fieldError) int { return cmp.Compare(a.Field, b.Field) })
	return out
}

// logFailure logs a server-side failure with the request context.
func logFailure(log *slog.Logger, r *http.Request, err error) {
	log.LogAttrs(r.Context(), slog.LevelError, "request failed",
		slog.String("method", r.Method), slog.String("path", r.URL.Path), slog.String("error", err.Error()))
}

// writeProblem sends err as application/problem+json.
func writeProblem(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	e, failure := clientError(err)
	if failure {
		logFailure(log, r, err)
	}
	p := problem{
		Type: "about:blank", Title: http.StatusText(e.Status), Status: e.Status,
		Detail: e.Message, Code: e.Code, RequestID: observe.RequestIDFrom(r.Context()),
		Errors: sortedFields(e.Fields),
	}
	mErr := marshalJSON(encodeProblem, &p, func(body []byte) error {
		e.applyHeader(w)
		h := w.Header()
		h.Set("Content-Type", "application/problem+json")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		w.WriteHeader(e.Status)
		_, _ = w.Write(body)
		return nil
	})
	if mErr != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}
}

// encodeProblem writes a problem document without reflection, in the
// member order of its struct.
func encodeProblem(enc *jsontext.Encoder, p *problem) error {
	str := func(name, v string, omitEmpty bool) error {
		if omitEmpty && v == "" {
			return nil
		}
		if err := enc.WriteToken(jsontext.String(name)); err != nil {
			return err
		}
		return enc.WriteToken(jsontext.String(v))
	}
	err := errors.Join(
		enc.WriteToken(jsontext.BeginObject),
		str("type", p.Type, false),
		str("title", p.Title, false),
		enc.WriteToken(jsontext.String("status")),
		enc.WriteToken(jsontext.Int(int64(p.Status))),
		str("detail", p.Detail, true),
		str("code", p.Code, true),
		str("request_id", p.RequestID, true),
	)
	if err != nil {
		return err
	}
	if len(p.Errors) > 0 {
		if err := errors.Join(enc.WriteToken(jsontext.String("errors")), enc.WriteToken(jsontext.BeginArray)); err != nil {
			return err
		}
		for _, f := range p.Errors {
			err := errors.Join(
				enc.WriteToken(jsontext.BeginObject),
				str("field", f.Field, false),
				str("message", f.Message, false),
				enc.WriteToken(jsontext.EndObject),
			)
			if err != nil {
				return err
			}
		}
		if err := enc.WriteToken(jsontext.EndArray); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

// ErrorViewFunc builds the view shown for an error in a Page group.
type ErrorViewFunc func(e *Error) View

// DefaultErrorView renders a minimal HTML page, escaped: a whole document
// alone, its heading and message inside a layout or for htmx.
func DefaultErrorView(e *Error) View { return defaultErrorPage{e} }

// defaultErrorPage is the view of [DefaultErrorView]. Alone it is a whole
// HTML document; inside a layout or for htmx, the error router renders its
// fragment instead, so that documents do not nest.
type defaultErrorPage struct{ e *Error }

func (p defaultErrorPage) title() string {
	return html.EscapeString(fmt.Sprintf("%d %s", p.e.Status, http.StatusText(p.e.Status)))
}

func (p defaultErrorPage) Render(_ context.Context, w io.Writer) error {
	title := p.title()
	_, err := fmt.Fprintf(w, "<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>%s</title></head>"+
		"<body><h1>%s</h1><p>%s</p></body></html>\n", title, title, html.EscapeString(p.e.Message))
	return err
}

// fragment is the page's content, without the document around it.
func (p defaultErrorPage) fragment() View {
	return ViewFunc(func(_ context.Context, w io.Writer) error {
		_, err := fmt.Fprintf(w, "<h1>%s</h1><p>%s</p>", p.title(), html.EscapeString(p.e.Message))
		return err
	})
}
