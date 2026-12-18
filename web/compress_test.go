package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var testCompression = CompressionConfig{Enabled: true, MinSize: 1024}

// gz runs h behind the middleware for a request with headers, and returns
// the response with its body decoded when it is gzip.
func gz(t *testing.T, h http.Handler, method string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	req := httptest.NewRequest(method, "/", nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	Compression(testCompression)(h).ServeHTTP(rec, req)
	resp := rec.Result()
	body := rec.Body.Bytes()
	if resp.Header.Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("gzip: %v", err)
		}
		if body, err = io.ReadAll(zr); err != nil {
			t.Fatalf("gzip body: %v", err)
		}
	}
	return resp, string(body)
}

func writes(ctype, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctype != "" {
			w.Header().Set("Content-Type", ctype)
		}
		io.WriteString(w, body)
	})
}

var sameOrigin = map[string]string{"Accept-Encoding": "gzip, deflate", "Sec-Fetch-Site": "same-origin", "Cookie": "s=1"}

func TestCompressHTML(t *testing.T) {
	page := strings.Repeat("<p>hello</p>", 400)
	resp, body := gz(t, writes("text/html; charset=utf-8", page), "GET", sameOrigin)
	if resp.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") ||
		resp.Header.Get("Content-Length") != "" || body != page {
		t.Errorf("headers %v, body ok %v", resp.Header, body == page)
	}
}

func TestCompressRequestRules(t *testing.T) {
	page := strings.Repeat("x", 4096)
	for _, c := range []struct {
		name    string
		method  string
		headers map[string]string
		want    bool
	}{
		{"no accept-encoding", "GET", map[string]string{"Sec-Fetch-Site": "same-origin"}, false},
		{"gzip refused", "GET", map[string]string{"Accept-Encoding": "gzip;q=0"}, false},
		{"head", "HEAD", map[string]string{"Accept-Encoding": "gzip"}, false},
		{"range", "GET", map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-10"}, false},
		{"cookie cross-site", "GET", map[string]string{"Accept-Encoding": "gzip", "Cookie": "s=1", "Sec-Fetch-Site": "cross-site"}, false},
		{"cookie same-site", "GET", map[string]string{"Accept-Encoding": "gzip", "Cookie": "s=1", "Sec-Fetch-Site": "same-site"}, false},
		{"cookie no fetch metadata", "GET", map[string]string{"Accept-Encoding": "gzip", "Cookie": "s=1"}, false},
		{"cookie none", "GET", map[string]string{"Accept-Encoding": "gzip", "Cookie": "s=1", "Sec-Fetch-Site": "none"}, true},
		{"cookie same-origin", "GET", sameOrigin, true},
		{"no cookie cross-site", "GET", map[string]string{"Accept-Encoding": "gzip", "Sec-Fetch-Site": "cross-site"}, true},
		{"no cookie no fetch metadata", "GET", map[string]string{"Accept-Encoding": "gzip"}, true},
		{"basic auth cross-site", "GET", map[string]string{"Accept-Encoding": "gzip", "Authorization": "Basic dTpw", "Sec-Fetch-Site": "cross-site"}, false},
		{"basic auth same-origin", "GET", map[string]string{"Accept-Encoding": "gzip", "Authorization": "Basic dTpw", "Sec-Fetch-Site": "same-origin"}, true},
	} {
		resp, body := gz(t, writes("text/plain", page), c.method, c.headers)
		if got := resp.Header.Get("Content-Encoding") == "gzip"; got != c.want {
			t.Errorf("%s: compressed = %v", c.name, got)
		}
		if c.method == "GET" && body != page {
			t.Errorf("%s: body changed", c.name)
		}
	}
}

func TestCompressResponseRules(t *testing.T) {
	big := strings.Repeat("y", 4096)
	for _, c := range []struct {
		name string
		h    http.Handler
		want bool
	}{
		{"json", writes("application/json", big), true},
		{"problem", writes("application/problem+json", big), true},
		{"svg", writes("image/svg+xml", big), true},
		{"png", writes("image/png", big), false},
		{"event-stream", writes("text/event-stream", big), false},
		{"encoded", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Encoding", "br")
			io.WriteString(w, big)
		}), false},
		{"no-transform", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Cache-Control", "private, no-transform")
			io.WriteString(w, big)
		}), false},
		{"partial", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusPartialContent)
			io.WriteString(w, big)
		}), false},
		{"small", writes("text/plain", strings.Repeat("z", 512)), false},
		{"declared small", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Length", "100")
			io.WriteString(w, strings.Repeat("z", 100))
		}), false},
		{"sniffed html", writes("", "<!doctype html><html>"+big), true},
	} {
		resp, body := gz(t, c.h, "GET", sameOrigin)
		if got := resp.Header.Get("Content-Encoding") == "gzip"; got != c.want {
			t.Errorf("%s: compressed = %v", c.name, got)
		}
		if len(body) == 0 {
			t.Errorf("%s: empty body", c.name)
		}
		if c.name == "small" && !strings.Contains(resp.Header.Get("Vary"), "Accept-Encoding") {
			t.Errorf("small: no Vary")
		}
		if c.name == "sniffed html" && resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
			t.Errorf("sniffed: %q", resp.Header.Get("Content-Type"))
		}
	}
}

func TestCompressEmpty(t *testing.T) {
	for _, code := range []int{http.StatusNoContent, http.StatusNotModified, http.StatusOK} {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(code)
			w.Write(nil)
		})
		resp, body := gz(t, h, "GET", sameOrigin)
		if resp.StatusCode != code || resp.Header.Get("Content-Encoding") != "" || body != "" {
			t.Errorf("%d: status %d, encoding %q, body %q", code, resp.StatusCode, resp.Header.Get("Content-Encoding"), body)
		}
	}
}

func TestCompressETag(t *testing.T) {
	big := strings.Repeat("e", 4096)
	for _, c := range []struct{ etag, body, want string }{
		{`"abc"`, big, `W/"abc"`},
		{`W/"abc"`, big, `W/"abc"`},
		{`"abc"`, "small", `"abc"`},
	} {
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("ETag", c.etag)
			io.WriteString(w, c.body)
		})
		if resp, _ := gz(t, h, "GET", sameOrigin); resp.Header.Get("ETag") != c.want {
			t.Errorf("%s, %d bytes: ETag %q", c.etag, len(c.body), resp.Header.Get("ETag"))
		}
	}
}

// rawGet requests url asking for gzip itself, so that the transport hands
// the body over undecoded.
func rawGet(t *testing.T, url string, headers map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

func TestCompressFlush(t *testing.T) {
	release := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, strings.Repeat("a", 100))
		w.(http.Flusher).Flush()
		<-release
		io.WriteString(w, strings.Repeat("b", 100))
		w.(http.Flusher).Flush()
	})
	srv := httptest.NewServer(Compression(testCompression)(h))
	defer srv.Close()
	defer close(release)
	resp := rawGet(t, srv.URL, sameOrigin)
	if resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("not compressed: %v", resp.Header)
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	first := make([]byte, 100)
	done := make(chan error, 1)
	go func() { _, err := io.ReadFull(zr, first); done <- err }()
	select {
	case err := <-done:
		if err != nil || string(first) != strings.Repeat("a", 100) {
			t.Errorf("first part: %q %v", first, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the first flush did not reach the client")
	}
}

func TestCompressController(t *testing.T) {
	var errs []error
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		errs = append(errs, rc.SetWriteDeadline(time.Now().Add(time.Minute)), rc.Flush())
	})
	srv := httptest.NewServer(Compression(testCompression)(h))
	defer srv.Close()
	rawGet(t, srv.URL, sameOrigin)
	if err := errors.Join(errs...); err != nil {
		t.Error(err)
	}
}

func TestNoCompression(t *testing.T) {
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.Handle("GET", "/plain", writes("text/plain", strings.Repeat("p", 4096)), Public(), NoCompression())
	r.Handle("GET", "/gz", writes("text/plain", strings.Repeat("p", 4096)), Public())
	r.Use(Compression(testCompression))
	srv := httptest.NewServer(r)
	defer srv.Close()
	if enc := rawGet(t, srv.URL+"/plain", sameOrigin).Header.Get("Content-Encoding"); enc != "" {
		t.Errorf("NoCompression route: %q", enc)
	}
	if enc := rawGet(t, srv.URL+"/gz", sameOrigin).Header.Get("Content-Encoding"); enc != "gzip" {
		t.Errorf("other route: %q", enc)
	}
}

// A panic once the response started aborts it: the client sees a
// truncated stream, not a complete one with an error message inside.
func TestCompressPanic(t *testing.T) {
	logs := &lockedBuffer{}
	r := NewRouter(RouterOptions{Logger: slog.New(slog.NewTextHandler(logs, nil))})
	r.Handle("GET", "/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, strings.Repeat("<p>x</p>", 512))
		w.(http.Flusher).Flush()
		panic("boom")
	}), Public())
	r.Use(Compression(testCompression))
	srv := httptest.NewServer(r)
	srv.Config.ErrorLog = nil
	defer srv.Close()
	resp := rawGet(t, srv.URL, sameOrigin)
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(zr)
	if err == nil || strings.Contains(string(body), "internal error") {
		t.Errorf("err %v, body ends %q", err, body[max(0, len(body)-20):])
	}
	for range 100 { // the server logs as it cuts the connection
		if strings.Contains(logs.String(), "boom") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("panic not logged")
}

func TestCompressServeContent(t *testing.T) {
	text := strings.Repeat("t", 4096)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "a.txt", time.Unix(0, 0), strings.NewReader(text))
	})
	resp, body := gz(t, h, "GET", sameOrigin)
	if resp.Header.Get("Content-Encoding") != "gzip" || body != text {
		t.Errorf("full: %v", resp.Header)
	}
	ranged := map[string]string{"Range": "bytes=0-9"}
	for k, v := range sameOrigin {
		ranged[k] = v
	}
	resp, body = gz(t, h, "GET", ranged)
	if resp.StatusCode != http.StatusPartialContent || resp.Header.Get("Content-Encoding") != "" || body != text[:10] {
		t.Errorf("range: %d %v %q", resp.StatusCode, resp.Header, body)
	}
	resp, _ = gz(t, h, "HEAD", sameOrigin)
	if resp.Header.Get("Content-Length") != "4096" || resp.Header.Get("Content-Encoding") != "" {
		t.Errorf("head: %v", resp.Header)
	}
}

func TestCompressDisabled(t *testing.T) {
	h := writes("text/plain", strings.Repeat("d", 4096))
	wrapped := Compression(CompressionConfig{Enabled: false})(h)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	wrapped.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "" {
		t.Error("compressed while disabled")
	}
}

func FuzzCompressible(f *testing.F) {
	for _, s := range []string{"text/html; charset=utf-8", "application/ld+json", "text/event-stream", "image/png", "", ";;", "TEXT/CSS"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := compressible(s)
		if isASCII(s) && got != compressible(strings.ToUpper(s)) {
			t.Errorf("%q: case changes the answer", s)
		}
	})
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

var _ = context.Background

// lockedBuffer is a buffer the server's goroutines and the test share.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A body that will not be compressed is not held back nor copied.
func TestCompressNoBuffering(t *testing.T) {
	for _, c := range []struct{ name, ctype, encoding string }{{"png", "image/png", ""}, {"encoded", "text/css", "gzip"}} {
		g := &gzipWriter{w: httptest.NewRecorder(), min: 1024, eligible: true}
		if c.ctype != "" {
			g.Header().Set("Content-Type", c.ctype)
		}
		if c.encoding != "" {
			g.Header().Set("Content-Encoding", c.encoding)
		}
		g.Write(make([]byte, 10))
		if !g.decided || g.compress || g.buf != nil {
			t.Errorf("%s: decided %v, compress %v, %d bytes held", c.name, g.decided, g.compress, len(g.buf))
		}
	}
	// A large text write goes to gzip without a copy into the buffer.
	g := &gzipWriter{w: httptest.NewRecorder(), min: 1024, eligible: true}
	g.Header().Set("Content-Type", "application/json")
	big := bytes.Repeat([]byte("a"), 5<<20)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	g.Write(big)
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 2<<20 {
		t.Errorf("a 5 MiB write allocated %d bytes", n)
	}
	g.finish()
}

// A panic before anything reached the client still gets a 500.
func TestCompressPanicBuffered(t *testing.T) {
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.Handle("GET", "/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<p>hi")
		panic("boom")
	}), Public())
	r.Use(Compression(testCompression))
	srv := httptest.NewServer(r)
	defer srv.Close()
	resp := rawGet(t, srv.URL, sameOrigin)
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusInternalServerError || strings.Contains(string(body), "<p>hi") {
		t.Errorf("status %d, body %q", resp.StatusCode, body)
	}
}

// A compressed response cannot be resumed by byte ranges of its encoding.
func TestCompressNoAcceptRanges(t *testing.T) {
	text := strings.Repeat("t", 4096)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "a.csv", time.Unix(0, 0), strings.NewReader(text))
	})
	resp, _ := gz(t, h, "GET", sameOrigin)
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("Accept-Ranges") != "" {
		t.Errorf("headers %v", resp.Header)
	}
}

// A goroutine that writes after the handler returned gets an error, not
// a crash.
func TestCompressWriteAfterReturn(t *testing.T) {
	g := &gzipWriter{w: httptest.NewRecorder(), min: 10, eligible: true}
	g.Header().Set("Content-Type", "text/plain")
	g.Write(bytes.Repeat([]byte("a"), 100))
	g.finish()
	if _, err := g.Write([]byte("late")); err == nil {
		t.Error("no error")
	}
	g.Flush()
}
