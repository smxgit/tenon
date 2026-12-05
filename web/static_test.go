package web

import (
	"net/http"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func staticFS() fstest.MapFS {
	return fstest.MapFS{
		"app.css":            {Data: []byte("body { color: red; }" + strings.Repeat(" ", 2000))},
		"js/app.js":          {Data: []byte("console.log(1)")},
		"logo.png":           {Data: []byte("\x89PNG\r\n\x1a\n....")},
		"LICENSE":            {Data: []byte("text")},
		".env":               {Data: []byte("SECRET=1")},
		".git/config":        {Data: []byte("x")},
		"x.0123456789ab.css": {Data: []byte("literal")},
	}
}

func TestStatic(t *testing.T) {
	r, _ := newTestRouter(t)
	a := r.Static("/static/", staticFS(), Public())

	css := a.Path("app.css")
	if !regexp.MustCompile(`^/static/app\.[0-9a-f]{12}\.css$`).MatchString(css) {
		t.Fatalf("Path(app.css) = %q", css)
	}
	if p := a.Path("/js/app.js"); !regexp.MustCompile(`^/static/js/app\.[0-9a-f]{12}\.js$`).MatchString(p) {
		t.Fatalf("Path(js/app.js) = %q", p)
	}
	if p := a.Path("LICENSE"); !regexp.MustCompile(`^/static/LICENSE\.[0-9a-f]{12}$`).MatchString(p) {
		t.Fatalf("Path(LICENSE) = %q", p)
	}
	if p := a.Path("missing.css"); p != "/static/missing.css" {
		t.Fatalf("Path(missing) = %q", p)
	}

	rec := do(r, "GET", css, "", "Accept-Encoding", "gzip")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		rec.Header().Get("Content-Type") != "text/css; charset=utf-8" || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("fingerprinted: %d %v", rec.Code, rec.Header())
	}
	etag := rec.Header().Get("ETag")

	rec = do(r, "GET", "/static/app.css", "")
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-cache" || !strings.HasPrefix(rec.Body.String(), "body") {
		t.Fatalf("plain: %d %v", rec.Code, rec.Header())
	}
	if rec := do(r, "GET", "/static/app.css", "", "If-None-Match", etag); rec.Code != 304 {
		t.Fatalf("revalidation = %d", rec.Code)
	}
	if rec := do(r, "GET", "/static/logo.png", "", "Accept-Encoding", "gzip"); rec.Header().Get("Content-Encoding") != "" ||
		rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("png: %v", rec.Header())
	}

	// An outdated fingerprint redirects to the current one.
	rec = do(r, "GET", "/static/app.000000000000.css", "")
	if rec.Code != 307 || rec.Header().Get("Location") != css || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("outdated: %d %v", rec.Code, rec.Header())
	}
	// A file whose real name looks fingerprinted is served as is.
	if rec := do(r, "GET", "/static/x.0123456789ab.css", ""); rec.Code != 200 || rec.Body.String() != "literal" {
		t.Fatalf("literal name: %d %q", rec.Code, rec.Body.String())
	}

	for _, p := range []string{"/static/.env", "/static/.git/config", "/static/nope.css", "/static/", "/static/../go.mod"} {
		if rec := do(r, "GET", p, ""); rec.Code != 404 && !(rec.Code == 307 && rec.Header().Get("Location") == "/go.mod") {
			t.Errorf("GET %s = %d", p, rec.Code)
		}
	}
	if rec := do(r, "POST", css, ""); rec.Code != 405 {
		t.Errorf("POST = %d", rec.Code)
	}
	if rec := do(r, "HEAD", css, ""); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("HEAD = %d, %d bytes", rec.Code, rec.Body.Len())
	}
}

func TestStaticAccess(t *testing.T) {
	r, _ := newTestRouter(t)
	defer func() {
		if p := recover(); p == nil || !strings.Contains(p.(string), "declares no access rule") {
			t.Fatalf("panic = %v", p)
		}
	}()
	r.Static("/static", staticFS())
}

func TestStaticRequire(t *testing.T) {
	r, _ := newTestRouter(t)
	a := r.Static("/private", staticFS(), Require(denyAll{}))
	rec := do(r, "GET", a.Path("app.css"), "")
	if rec.Code != 403 || !strings.Contains(rec.Header().Get("Content-Type"), "problem+json") {
		t.Fatalf("denied: %d %v", rec.Code, rec.Header())
	}
}

type denyAll struct{}

func (denyAll) Authorize(*http.Request) error { return Forbidden("no") }
func (denyAll) String() string                { return "deny-all" }

func TestFingerprint(t *testing.T) {
	for name, want := range map[string]string{
		"app.css": "app.HASH.css", "css/app.min.css": "css/app.min.HASH.css",
		"LICENSE": "LICENSE.HASH", ".hidden": ".hidden.HASH",
	} {
		if got := fingerprint(name, "HASH"); got != want {
			t.Errorf("fingerprint(%q) = %q, want %q", name, got, want)
		}
	}
	h := "0123456789ab"
	for _, name := range []string{"app.css", "css/app.min.css", "LICENSE"} {
		if got, ok := unfingerprint(fingerprint(name, h)); !ok || got != name {
			t.Errorf("unfingerprint(fingerprint(%q)) = %q, %v", name, got, ok)
		}
	}
	if _, ok := unfingerprint("app.css"); ok {
		t.Error("unfingerprint accepted a plain name")
	}
}

func FuzzUnfingerprint(f *testing.F) {
	f.Add("css/app.0123456789ab.css")
	f.Add("..0123456789ab..")
	f.Add("/a/b/c")
	f.Fuzz(func(t *testing.T, name string) {
		plain, ok := unfingerprint(name)
		if ok && len(plain) != len(name)-13 {
			t.Fatalf("unfingerprint(%q) = %q", name, plain)
		}
	})
}
