package web

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func tagOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// serve runs h on a router route with opts, behind mw, and returns a
// function that sends a request with method and headers.
func serve(t *testing.T, h http.HandlerFunc, mw []Middleware, opts ...Option) func(method string, headers map[string]string) (*http.Response, string) {
	t.Helper()
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.Handle("GET", "/", h, append(opts, Public())...)
	r.Handle("HEAD", "/", h, append(opts, Public())...)
	r.Handle("POST", "/", h, append(opts, Public())...)
	for _, m := range mw {
		r.Use(m)
	}
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return func(method string, headers map[string]string) (*http.Response, string) {
		req, _ := http.NewRequest(method, srv.URL, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
}

func plainText(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, body)
	}
}

func TestETagSet(t *testing.T) {
	do := serve(t, plainText("hello"), nil, ETag())
	resp, body := do("GET", nil)
	if resp.StatusCode != 200 || body != "hello" || resp.Header.Get("ETag") != tagOf("hello") ||
		resp.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("%d %q %v", resp.StatusCode, body, resp.Header)
	}
}

func TestETag304(t *testing.T) {
	do := serve(t, plainText("hello"), nil, ETag())
	tag := tagOf("hello")
	for _, inm := range []string{tag, "W/" + tag, `"x", ` + tag, "*"} {
		resp, body := do("GET", map[string]string{"If-None-Match": inm})
		want := tag
		if inm == "W/"+tag {
			want = inm
		}
		if resp.StatusCode != 304 || body != "" || resp.Header.Get("ETag") != want ||
			resp.Header.Get("Content-Type") != "" || resp.Header.Get("Content-Length") != "" {
			t.Errorf("%s: %d %q %v", inm, resp.StatusCode, body, resp.Header)
		}
	}
	if resp, _ := do("GET", map[string]string{"If-None-Match": `"other"`}); resp.StatusCode != 200 {
		t.Errorf("other tag: %d", resp.StatusCode)
	}
}

func TestETagSkips(t *testing.T) {
	big := strings.Repeat("b", 1<<20+1)
	cases := map[string]struct {
		h      http.HandlerFunc
		method string
	}{
		"post": {plainText("hello"), "POST"},
		"201":  {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(201); io.WriteString(w, "made") }, "GET"},
		"404":  {func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, "GET"},
		"cookie": {func(w http.ResponseWriter, r *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "flash", Value: "1"})
			io.WriteString(w, "hello")
		}, "GET"},
		"big": {plainText(big), "GET"},
		"own": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"v1"`)
			io.WriteString(w, "hello")
		}, "GET"},
		"no-store": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			io.WriteString(w, "hello")
		}, "GET"},
	}
	for name, c := range cases {
		do := serve(t, c.h, nil, ETag())
		resp, body := do(c.method, map[string]string{"If-None-Match": "*"})
		etag := resp.Header.Get("ETag")
		if resp.StatusCode == 304 || (name != "own" && etag != "") || (name == "own" && etag != `"v1"`) {
			t.Errorf("%s: %d, ETag %q", name, resp.StatusCode, etag)
		}
		if name == "big" && body != big {
			t.Errorf("big: %d bytes", len(body))
		}
	}
}

func TestETagHEAD(t *testing.T) {
	do := serve(t, plainText("hello"), nil, ETag())
	resp, _ := do("HEAD", nil)
	if resp.Header.Get("ETag") != tagOf("hello") {
		t.Errorf("HEAD ETag %q", resp.Header.Get("ETag"))
	}
	if resp, _ := do("HEAD", map[string]string{"If-None-Match": tagOf("hello")}); resp.StatusCode != 304 {
		t.Errorf("HEAD: %d", resp.StatusCode)
	}
}

func TestETagFlush(t *testing.T) {
	release := make(chan struct{})
	h := func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "first\n")
		w.(http.Flusher).Flush()
		<-release
		io.WriteString(w, "second\n")
	}
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.Handle("GET", "/", http.HandlerFunc(h), ETag(), Public())
	srv := httptest.NewServer(r)
	defer srv.Close()
	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got := make(chan string, 1)
	go func() { l, _ := bufio.NewReader(resp.Body).ReadString('\n'); got <- l }()
	select {
	case l := <-got:
		if l != "first\n" || resp.Header.Get("ETag") != "" {
			t.Errorf("%q, ETag %q", l, resp.Header.Get("ETag"))
		}
	case <-time.After(2 * time.Second):
		t.Error("the flushed part did not arrive")
	}
	close(release)
}

func TestETagPanic(t *testing.T) {
	do := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "partial")
		panic("boom")
	}, nil, ETag())
	if resp, body := do("GET", nil); resp.StatusCode != 500 || strings.Contains(body, "partial") {
		t.Errorf("%d %q", resp.StatusCode, body)
	}
}

func TestETagCompressed(t *testing.T) {
	page := strings.Repeat("<p>hello</p>", 400)
	do := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, page)
	}, []Middleware{Compression(testCompression)}, ETag())
	resp, _ := do("GET", sameOrigin)
	tag := resp.Header.Get("ETag")
	if resp.Header.Get("Content-Encoding") != "gzip" || tag != "W/"+tagOf(page) {
		t.Fatalf("encoding %q, ETag %q", resp.Header.Get("Content-Encoding"), tag)
	}
	h := map[string]string{"If-None-Match": tag}
	for k, v := range sameOrigin {
		h[k] = v
	}
	if resp, _ := do("GET", h); resp.StatusCode != 304 {
		t.Errorf("revalidation: %d", resp.StatusCode)
	}
}

func TestCacheControl(t *testing.T) {
	cases := map[string]struct {
		h    http.HandlerFunc
		want string
	}{
		"200": {plainText("hello"), "max-age=60"},
		"404": {func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, ""},
		"err": {func(w http.ResponseWriter, r *http.Request) {
			writeProblem(w, r, slog.New(slog.DiscardHandler), NotFound("no such thing"))
		}, "no-store"},
		"own": {func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private")
			io.WriteString(w, "x")
		}, "private"},
		"none": {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }, "max-age=60"},
	}
	for name, c := range cases {
		do := serve(t, c.h, nil, CacheControl("max-age=60"))
		if resp, _ := do("GET", nil); resp.Header.Get("Cache-Control") != c.want {
			t.Errorf("%s: %q", name, resp.Header.Get("Cache-Control"))
		}
	}
}

func TestCacheControlWithETag(t *testing.T) {
	for name, opts := range map[string][]Option{
		"etag first": {ETag(), CacheControl("max-age=60")},
		"cc first":   {CacheControl("max-age=60"), ETag()},
	} {
		do := serve(t, plainText("hello"), nil, opts...)
		resp, _ := do("GET", nil)
		resp304, _ := do("GET", map[string]string{"If-None-Match": tagOf("hello")})
		if resp.Header.Get("Cache-Control") != "max-age=60" || resp304.StatusCode != 304 ||
			resp304.Header.Get("Cache-Control") != "max-age=60" {
			t.Errorf("%s: %q, %d %q", name, resp.Header.Get("Cache-Control"), resp304.StatusCode, resp304.Header.Get("Cache-Control"))
		}
	}
}

func TestETagController(t *testing.T) {
	do := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
			w.WriteHeader(500)
			return
		}
		io.WriteString(w, "ok")
	}, nil, ETag())
	if resp, body := do("GET", nil); resp.StatusCode != 200 || body != "ok" {
		t.Errorf("%d %q", resp.StatusCode, body)
	}
}

func TestCacheControlEmptyPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	CacheControl("")
}

// Installed for every route, behind compression, a panic still gets a
// 500 and no tag.
func TestETagGlobalPanic(t *testing.T) {
	do := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "partial")
		panic("boom")
	}, []Middleware{Compression(testCompression), ETag()})
	resp, body := do("GET", sameOrigin)
	if resp.StatusCode != 500 || strings.Contains(body, "partial") || resp.Header.Get("ETag") != "" {
		t.Errorf("%d %q, ETag %q", resp.StatusCode, body, resp.Header.Get("ETag"))
	}
}

// The 304 of a compressed response carries the tag and Vary of its 200.
func TestETag304Compressed(t *testing.T) {
	page := strings.Repeat("<p>hello</p>", 400)
	do := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, page)
	}, []Middleware{Compression(testCompression)}, ETag())
	resp, _ := do("GET", sameOrigin)
	h := map[string]string{"If-None-Match": resp.Header.Get("ETag")}
	for k, v := range sameOrigin {
		h[k] = v
	}
	r304, _ := do("GET", h)
	if r304.StatusCode != 304 || r304.Header.Get("ETag") != resp.Header.Get("ETag") ||
		!strings.Contains(strings.Join(r304.Header.Values("Vary"), ","), "Accept-Encoding") {
		t.Errorf("200 %v / 304 %v", resp.Header, r304.Header)
	}
}

func FuzzMatchesETag(f *testing.F) {
	tag := tagOf("hello")
	for _, s := range []string{tag, "W/" + tag, "*", `"a,b", ` + tag, "", ",,", `W/"`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, header string) {
		got, ok := matchETag(header, tag)
		if ok && got != "*" && got != tag && got != "W/"+tag {
			t.Errorf("%q matched as %q", header, got)
		}
		if ok && !strings.Contains(header, got) {
			t.Errorf("%q: %q is not in it", header, got)
		}
	})
}
