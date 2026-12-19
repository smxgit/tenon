package web

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
)

// maxETagBody is the largest body ETag hashes; a larger one is sent as
// it comes, with no ETag.
const maxETagBody = 1 << 20

// ETag lets the browser revalidate the responses of a route, or of every
// route of a group: a GET or HEAD answered 200 gets a strong ETag, the
// first 16 bytes of the body's SHA-256, and a request whose If-None-Match
// holds it gets 304 with no body. An htmx fragment polled every few
// seconds then costs one empty response while it does not change.
//
// With no Cache-Control set by the handler or by [CacheControl], it sets
// "no-cache": the browser keeps the response but asks each time.
//
// It holds the body back, up to 1 MiB, until the handler returns. It
// leaves alone a response that sets a cookie (the session's included),
// that is marked no-store, that has its own ETag, that is larger, or
// that the handler flushes, such as a stream.
func ETag() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			e := &etagWriter{w: w, r: r}
			next.ServeHTTP(e, r)
			e.finish() // not after a panic: the router answers 500
		})
	}
}

// etagWriter holds a 200 response back to hash it.
type etagWriter struct {
	w    http.ResponseWriter
	r    *http.Request
	code int // 200 once the handler started a response it may tag
	buf  []byte
	pass bool // everything goes through as it comes
}

func (e *etagWriter) Header() http.Header { return e.w.Header() }

// Unwrap lets http.ResponseController reach the connection.
func (e *etagWriter) Unwrap() http.ResponseWriter { return e.w }

func (e *etagWriter) WriteHeader(code int) {
	switch {
	case e.pass || code < 200:
		e.w.WriteHeader(code)
	case e.code != 0:
		// a second WriteHeader: net/http ignores it too
	case code != http.StatusOK || !e.taggable():
		e.pass = true
		e.w.WriteHeader(code)
	default:
		e.code = code
	}
}

func (e *etagWriter) Write(p []byte) (int, error) {
	if !e.pass && e.code == 0 {
		e.WriteHeader(http.StatusOK)
	}
	if e.pass {
		return e.w.Write(p)
	}
	if len(e.buf)+len(p) > maxETagBody {
		e.release()
		return e.w.Write(p)
	}
	e.buf = append(e.buf, p...)
	return len(p), nil
}

// Flush sends what is held back: a flushed response is a stream, and is
// not tagged.
func (e *etagWriter) Flush() {
	if !e.pass {
		if e.code == 0 {
			e.code = http.StatusOK
		}
		e.release()
	}
	http.NewResponseController(e.w).Flush()
}

// release sends what is held back and lets the rest through.
func (e *etagWriter) release() {
	e.pass = true
	if e.code != 0 {
		e.w.WriteHeader(e.code)
	}
	if len(e.buf) > 0 {
		e.w.Write(e.buf)
		e.buf = nil
	}
}

// committed and discard make the router's recovery send a 500 when the
// handler panics while the response is held back: see startedWriter.
func (e *etagWriter) committed() bool { return e.pass }

func (e *etagWriter) discard() { e.code, e.buf = 0, nil }

// taggable reports whether the headers set so far allow an ETag.
func (e *etagWriter) taggable() bool {
	h := e.w.Header()
	return h.Get("ETag") == "" && !strings.Contains(h.Get("Cache-Control"), "no-store")
}

// finish tags the response held back and answers 200 or 304.
func (e *etagWriter) finish() {
	if e.pass || e.code == 0 {
		return
	}
	// The session sets its cookie when the header goes out: have it do so
	// now, to see it.
	if c, ok := below[interface{ CommitHeader() }](e.w); ok {
		c.CommitHeader()
	}
	h := e.w.Header()
	if len(h.Values("Set-Cookie")) > 0 || !e.taggable() {
		e.release()
		return
	}
	sum := sha256.Sum256(e.buf)
	tag := `"` + hex.EncodeToString(sum[:16]) + `"`
	h.Set("ETag", tag)
	if _, ok := below[*cacheControlWriter](e.w); !ok && h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-cache")
	}
	if got, ok := matchETag(e.r.Header.Get("If-None-Match"), tag); ok {
		// A 304 carries the headers its 200 had: the tag in the form the
		// client got it (compression makes it weak), and compression's
		// Vary on text types.
		if got != "*" {
			h.Set("ETag", got)
		}
		if _, ok := below[*gzipWriter](e.w); ok && compressible(h.Get("Content-Type")) &&
			!slices.Contains(h.Values("Vary"), "Accept-Encoding") {
			h.Add("Vary", "Accept-Encoding")
		}
		h.Del("Content-Type")
		h.Del("Content-Length")
		e.buf = nil
		e.code = http.StatusNotModified
	}
	e.release()
}

// matchETag returns the entry of an If-None-Match value that matches tag,
// with the weak comparison of RFC 9110: W/ is ignored on both sides.
func matchETag(header, tag string) (string, bool) {
	tag = strings.TrimPrefix(tag, "W/")
	for t := range strings.SplitSeq(header, ",") {
		t = strings.TrimSpace(t)
		if t == "*" || strings.TrimPrefix(t, "W/") == tag {
			return t, true
		}
	}
	return "", false
}

// below returns the first writer of type T in the Unwrap chain from w.
func below[T any](w http.ResponseWriter) (T, bool) {
	for {
		if t, ok := w.(T); ok {
			return t, true
		}
		u, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			var zero T
			return zero, false
		}
		w = u.Unwrap()
	}
}

// CacheControl sets the Cache-Control header of the responses of a
// route, or of every route of a group, to value: on 2xx and 304
// responses that have none. Errors keep their own (no-store).
//
//	r.GET("/products", list, web.Public(), web.CacheControl("max-age=60"))
//
// It panics on an empty value.
func CacheControl(value string) Middleware {
	if value == "" {
		panic("web: CacheControl needs a value")
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(&cacheControlWriter{ResponseWriter: w, value: value}, r)
		})
	}
}

// cacheControlWriter sets Cache-Control when the header goes out.
type cacheControlWriter struct {
	http.ResponseWriter
	value string
	done  bool
}

func (c *cacheControlWriter) WriteHeader(code int) {
	if code >= 200 {
		c.apply(code)
	}
	c.ResponseWriter.WriteHeader(code)
}

func (c *cacheControlWriter) Write(p []byte) (int, error) {
	c.apply(http.StatusOK)
	return c.ResponseWriter.Write(p)
}

func (c *cacheControlWriter) Flush() {
	c.apply(http.StatusOK)
	http.NewResponseController(c.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the connection.
func (c *cacheControlWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *cacheControlWriter) apply(code int) {
	if c.done {
		return
	}
	c.done = true
	h := c.Header()
	if (code/100 == 2 || code == http.StatusNotModified) && h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", c.value)
	}
}
