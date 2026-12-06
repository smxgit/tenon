// Package observe provides logging, request correlation and health checks.
//
// Logs are written with log/slog, in JSON by default. The [RequestID]
// middleware gives each request an identifier and reads the W3C traceparent
// header; handlers wrapped by [WithRequestContext] add both to every record
// logged with the request's context. [Health] aggregates health checks behind
// /livez and /readyz handlers, meant for a management port.
package observe

import (
	"context"
	"fmt"
	"io"
	"log/slog"
)

// LogConfig sets the structured logs: minimum level and format. It
// configures [NewLogger] and is bound from the "log" section.
type LogConfig struct {
	// Level is the minimum level: debug, info, warn or error, optionally
	// with an offset such as info+2.
	Level slog.Level `cfg:"level" default:"info"`
	// Format is json or text.
	Format string `cfg:"format" default:"json"`
	// Source adds the file and line of the logging call.
	Source bool `cfg:"source"`
}

// NewLogger returns a logger writing to w, with request identifiers added by
// [WithRequestContext].
func NewLogger(w io.Writer, cfg LogConfig) (*slog.Logger, error) {
	opts := &slog.HandlerOptions{Level: cfg.Level, AddSource: cfg.Source}
	var h slog.Handler
	switch cfg.Format {
	case "json", "":
		h = slog.NewJSONHandler(w, opts)
	case "text":
		h = slog.NewTextHandler(w, opts)
	default:
		return nil, fmt.Errorf("observe: log format %q: use json or text", cfg.Format)
	}
	return slog.New(WithRequestContext(h)), nil
}

// WithRequestContext wraps h so that every record logged with a request
// context carries request_id, and trace_id and span_id when the request had
// a valid traceparent header. Use it to wrap any other handler, such as one
// from an OpenTelemetry starter.
func WithRequestContext(h slog.Handler) slog.Handler {
	return contextHandler{h}
}

type contextHandler struct {
	slog.Handler
}

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := RequestIDFrom(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	if tc, ok := TraceFrom(ctx); ok {
		r.AddAttrs(slog.String("trace_id", tc.TraceID), slog.String("span_id", tc.SpanID))
	}
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(attrs)}
}

func (h contextHandler) WithGroup(name string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(name)}
}
