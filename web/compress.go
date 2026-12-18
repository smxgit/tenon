package web

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// CompressionConfig is the server.compression section.
type CompressionConfig struct {
	// Enabled gzips dynamic text responses for the browsers that accept
	// it, except for a request carrying cookies that another site may
	// have triggered (see [Compression]).
	Enabled bool `cfg:"enabled" default:"true"`
	// MinSize is the smallest body, in bytes, worth compressing.
	MinSize int `cfg:"min-size" default:"1024"`
}

// Compression returns a middleware that gzips responses of a text type
// (HTML, CSS, JavaScript, JSON, XML, SVG…) of at least c.MinSize bytes.
//
// It never compresses a request with cookies or an Authorization header
// unless the browser states, in Sec-Fetch-Site, that the site itself or
// the user sent it: a page of another site cannot then measure the
// compressed size of a response holding the user's secrets (the BREACH
// attack). Neither are compressed
// HEAD and Range requests, server-sent events, responses already
// encoded, marked no-transform, of status 204 or 206, or of a route with
// [NoCompression]. A compressed response loses its Content-Length and
// has its ETag made weak; each response of a text type gets
// Vary: Accept-Encoding. Flush works, and so does http.ResponseController.
// tenon installs it from server.compression.
func Compression(c CompressionConfig) func(http.Handler) http.Handler {
	if c.MinSize < 0 {
		panic(fmt.Sprintf("web: compression min-size %d is negative", c.MinSize))
	}
	return func(next http.Handler) http.Handler {
		if !c.Enabled {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			g := &gzipWriter{w: w, min: c.MinSize, eligible: mayCompress(r)}
			r = r.WithContext(context.WithValue(r.Context(), compressKey{}, g))
			done := false
			defer func() {
				if done {
					g.finish()
				}
				// On a panic the stream stays unfinished: the response is
				// cut, not made to look complete.
			}()
			next.ServeHTTP(g, r)
			done = true
		})
	}
}

// NoCompression keeps the responses of a route, or of every route of a
// group, uncompressed. The Sec-Fetch-Site rule of [Compression] stops a
// page of another site from measuring responses, not an attacker who sees
// the network: when a page loads a fragment of the same site (hx-get,
// hx-trigger="load") with text taken from its own URL, that request is
// same-origin and compressed. A route that shows a secret next to text an
// attacker can choose that way takes NoCompression.
func NoCompression() Option {
	return Middleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if g, ok := r.Context().Value(compressKey{}).(*gzipWriter); ok {
				g.off = true
			}
			next.ServeHTTP(w, r)
		})
	})
}

type compressKey struct{}

// mayCompress reports whether the response to r may be compressed.
func mayCompress(r *http.Request) bool {
	if r.Method == http.MethodHead || r.Header.Get("Range") != "" || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
		return false
	}
	if r.Header.Get("Cookie") == "" && r.Header.Get("Authorization") == "" {
		return true // no credential the browser adds on its own: no user secret
	}
	site := r.Header.Get("Sec-Fetch-Site")
	return site == "same-origin" || site == "none"
}

// compressible reports whether a response of type ctype gains from gzip.
func compressible(ctype string) bool {
	mt, _, err := mime.ParseMediaType(ctype)
	if err != nil {
		return false
	}
	switch {
	case mt == "text/event-stream":
		return false
	case strings.HasPrefix(mt, "text/"), strings.HasSuffix(mt, "+json"), strings.HasSuffix(mt, "+xml"):
		return true
	}
	switch mt {
	case "application/json", "application/javascript", "application/xml", "application/wasm", "image/svg+xml":
		return true
	}
	return false
}

var gzipPool = sync.Pool{New: func() any { return gzip.NewWriter(nil) }}

// gzipWriter holds back the start of a response until it knows whether to
// compress it: at min bytes, at a Flush, or at the end.
type gzipWriter struct {
	w        http.ResponseWriter
	min      int
	eligible bool // the request allows compression
	off      bool // the route opted out

	code     int // recorded by WriteHeader, 0 before
	buf      []byte
	decided  bool
	compress bool
	finished bool
	zw       *gzip.Writer
}

func (g *gzipWriter) Header() http.Header { return g.w.Header() }

// Unwrap gives http.ResponseController the connection's writer.
func (g *gzipWriter) Unwrap() http.ResponseWriter { return g.w }

func (g *gzipWriter) WriteHeader(code int) {
	if g.decided || g.code != 0 {
		if g.decided && !g.compress && g.code == 0 {
			g.w.WriteHeader(code)
		}
		return
	}
	if code >= 100 && code < 200 {
		g.w.WriteHeader(code) // informational: sent at once
		return
	}
	g.code = code
	if !g.eligible || !okStatus(code) || g.declaredSmall() {
		g.decide(false, nil)
	}
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if g.finished {
		return 0, errWriteAfterReturn
	}
	if !g.decided {
		if len(p) == 0 {
			return 0, nil
		}
		if g.code == 0 {
			g.code = http.StatusOK
		}
		switch {
		case !g.eligible || g.declaredSmall() || g.plain(p):
			g.decide(false, p)
		case len(g.buf)+len(p) < g.min:
			g.buf = append(g.buf, p...) // held back until min
			return len(p), nil
		default:
			g.decide(true, p)
		}
	}
	if g.compress {
		return g.zw.Write(p)
	}
	return g.w.Write(p)
}

var errWriteAfterReturn = errors.New("web: write after the handler returned")

// Flush decides, as the size is unknown, and flushes what is written.
func (g *gzipWriter) Flush() {
	if g.finished {
		return
	}
	if !g.decided {
		if g.code == 0 && len(g.buf) == 0 {
			g.code = http.StatusOK
		}
		g.decide(len(g.buf) > 0, nil)
	}
	if g.compress {
		g.zw.Flush()
	}
	http.NewResponseController(g.w).Flush()
}

// finish ends the response once the handler returned.
func (g *gzipWriter) finish() {
	defer func() { g.finished = true }()
	if !g.decided {
		if g.code == 0 && len(g.buf) == 0 {
			return // nothing written: net/http sends its default
		}
		g.decide(false, nil) // below min
	}
	if g.compress {
		g.zw.Close()
		g.zw.Reset(nil)
		gzipPool.Put(g.zw)
		g.zw = nil
	}
}

// committed reports whether the status went out, and discard drops what
// is held back, so that the router's recovery can still send a 500 after
// a panic: see startedWriter.
func (g *gzipWriter) committed() bool { return g.decided }

func (g *gzipWriter) discard() { g.code, g.buf = 0, nil }

// plain reports whether the response, whose body starts with p when
// nothing is held back, is known not to be compressed.
func (g *gzipWriter) plain(p []byte) bool {
	h := g.w.Header()
	if h.Get("Content-Encoding") != "" || strings.Contains(h.Get("Cache-Control"), "no-transform") {
		return true
	}
	ctype := h.Get("Content-Type")
	if ctype == "" && len(g.buf) == 0 {
		ctype = http.DetectContentType(p)
	}
	return ctype != "" && !compressible(ctype)
}

// decide sets the headers, sends the status and what is held back,
// compressed if want and every rule allows it; next is the write that
// made it decide, for sniffing a missing Content-Type.
func (g *gzipWriter) decide(want bool, next []byte) {
	g.decided = true
	h := g.w.Header()
	ctype := h.Get("Content-Type")
	if ctype == "" && h.Get("Content-Encoding") == "" && len(g.buf)+len(next) > 0 {
		sample := g.buf
		if len(sample) < 512 && len(next) > 0 {
			sample = append(sample[:len(sample):len(sample)], next[:min(len(next), 512-len(sample))]...)
		}
		ctype = http.DetectContentType(sample)
		h.Set("Content-Type", ctype)
	}
	text := compressible(ctype)
	if text {
		h.Add("Vary", "Accept-Encoding")
	}
	g.compress = want && text && g.eligible && !g.off && okStatus(g.code) &&
		h.Get("Content-Encoding") == "" && !strings.Contains(h.Get("Cache-Control"), "no-transform")
	if g.compress {
		h.Set("Content-Encoding", "gzip")
		h.Del("Content-Length")
		h.Del("Accept-Ranges") // ranges would count bytes of the identity body
		if et := h.Get("ETag"); et != "" && !strings.HasPrefix(et, "W/") {
			h.Set("ETag", "W/"+et)
		}
		g.zw = gzipPool.Get().(*gzip.Writer)
		g.zw.Reset(g.w)
	}
	if g.code != 0 {
		g.w.WriteHeader(g.code)
	}
	if len(g.buf) > 0 {
		buf := g.buf
		g.buf = nil
		if g.compress {
			g.zw.Write(buf)
		} else {
			g.w.Write(buf)
		}
	}
}

// declaredSmall reports whether the handler declared a body below min.
func (g *gzipWriter) declaredSmall() bool {
	n, err := strconv.Atoi(g.w.Header().Get("Content-Length"))
	return err == nil && n < g.min
}

// okStatus reports whether a response of status code may be compressed.
func okStatus(code int) bool {
	return code >= 200 && code < 300 && code != http.StatusNoContent && code != http.StatusPartialContent
}
