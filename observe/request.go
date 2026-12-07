package observe

import (
	"context"
	"net/http"
	"strings"
	"uuid"
)

// RequestIDHeader carries the request identifier, in both directions.
const RequestIDHeader = "X-Request-ID"

// maxRequestIDLen bounds an incoming request identifier.
const maxRequestIDLen = 128

type ctxKey int

const (
	requestIDKey ctxKey = iota
	traceKey
)

// Trace is the W3C trace context of a request.
type Trace struct {
	// TraceID is 32 lowercase hex digits.
	TraceID string
	// SpanID is the parent span: 16 lowercase hex digits.
	SpanID string
	// Sampled reports the sampled flag.
	Sampled bool
}

// RequestID is a middleware that gives each request an identifier. It keeps
// an incoming X-Request-ID when it is 1 to 128 characters of letters,
// digits, '.', '_', ':' or '-', and generates a UUIDv7 otherwise, so that a
// client cannot inject arbitrary text into the logs. The identifier is set
// on the response and stored in the request context, with the trace context
// of a valid traceparent header.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(RequestIDHeader)
		if !validRequestID(id) {
			id = uuid.NewV7().String()
		}
		w.Header().Set(RequestIDHeader, id)
		ctx := context.WithValue(r.Context(), requestIDKey, id)
		if tc, ok := ParseTraceparent(r.Header.Get("Traceparent")); ok {
			ctx = context.WithValue(ctx, traceKey, tc)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		ok := c == '.' || c == '_' || c == ':' || c == '-' ||
			(c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !ok {
			return false
		}
	}
	return true
}

// RequestIDFrom returns the request identifier stored by [RequestID], or "".
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// WithTrace returns a copy of ctx that carries t, for work that continues
// a request elsewhere, such as a background job.
func WithTrace(ctx context.Context, t Trace) context.Context {
	return context.WithValue(ctx, traceKey, t)
}

// TraceFrom returns the trace context stored by [RequestID].
func TraceFrom(ctx context.Context) (Trace, bool) {
	tc, ok := ctx.Value(traceKey).(Trace)
	return tc, ok
}

// ParseTraceparent parses a W3C traceparent header, version 00 or a later
// version read the same way. All-zero identifiers are invalid.
func ParseTraceparent(h string) (Trace, bool) {
	// version-traceid-spanid-flags: 2+1+32+1+16+1+2 = 55 characters.
	if len(h) < 55 || h[2] != '-' || h[35] != '-' || h[52] != '-' {
		return Trace{}, false
	}
	version, traceID, spanID, flags := h[:2], h[3:35], h[36:52], h[53:55]
	if !lowerHex(version) || version == "ff" || !lowerHex(traceID) || !lowerHex(spanID) || !lowerHex(flags) {
		return Trace{}, false
	}
	if version == "00" && len(h) != 55 {
		return Trace{}, false
	}
	if len(h) > 55 && h[55] != '-' {
		return Trace{}, false
	}
	if strings.Trim(traceID, "0") == "" || strings.Trim(spanID, "0") == "" {
		return Trace{}, false
	}
	sampled := (fromHex(flags[1]) & 1) == 1
	return Trace{TraceID: traceID, SpanID: spanID, Sampled: sampled}, true
}

func lowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func fromHex(c byte) byte {
	if c >= 'a' {
		return c - 'a' + 10
	}
	return c - '0'
}
