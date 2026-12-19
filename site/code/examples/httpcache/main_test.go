package main

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
)

func start(t *testing.T) string {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL
}

// gzip is what browsers send; the Go client would decompress silently,
// so the tests ask explicitly and read the raw answer.
const gzip = "gzip"

// A large JSON answer is compressed; a small one, and a route with
// NoCompression, are not.
func TestCompression(t *testing.T) {
	base := start(t)
	big := sitetest.Send(t, "GET", base+"/api/catalog", "", "", "Accept-Encoding", gzip)
	small := sitetest.Send(t, "GET", base+"/api/stock", "", "", "Accept-Encoding", gzip)
	off := sitetest.Send(t, "GET", base+"/api/search?q=tea", "", "", "Accept-Encoding", gzip)
	if big.Header.Get("Content-Encoding") != "gzip" || big.Header.Get("Vary") == "" || !strings.Contains(big.Header.Get("Vary"), "Accept-Encoding") {
		t.Errorf("catalog: %v", big.Header)
	}
	if small.Header.Get("Content-Encoding") != "" || off.Header.Get("Content-Encoding") != "" {
		t.Errorf("stock %q, search %q", small.Header.Get("Content-Encoding"), off.Header.Get("Content-Encoding"))
	}
	// With a session cookie and no sign that the site itself asked, the
	// response is not compressed (BREACH).
	cookie := sitetest.Send(t, "GET", base+"/api/catalog", "", "", "Accept-Encoding", gzip, "Cookie", "session=x")
	same := sitetest.Send(t, "GET", base+"/api/catalog", "", "", "Accept-Encoding", gzip, "Cookie", "session=x", "Sec-Fetch-Site", "same-origin")
	if cookie.Header.Get("Content-Encoding") != "" || same.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("with cookie: %q; same-origin: %q", cookie.Header.Get("Content-Encoding"), same.Header.Get("Content-Encoding"))
	}
}

// CacheControl applies to successes; errors keep no-store.
func TestCacheControl(t *testing.T) {
	base := start(t)
	ok := sitetest.Send(t, "GET", base+"/api/catalog", "", "")
	if ok.Header.Get("Cache-Control") != "public, max-age=60" {
		t.Errorf("catalog: %q", ok.Header.Get("Cache-Control"))
	}
	missing := sitetest.Send(t, "GET", base+"/api/nothing", "", "")
	if missing.Status != 404 || missing.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("404: %d %q", missing.Status, missing.Header.Get("Cache-Control"))
	}
}

// The ETag comes back in If-None-Match: 304, no body.
func TestETag(t *testing.T) {
	base := start(t)
	first := sitetest.Send(t, "GET", base+"/api/stock", "", "")
	tag := first.Header.Get("ETag")
	if tag == "" || first.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("first: %v", first.Header)
	}
	again := sitetest.Send(t, "GET", base+"/api/stock", "", "", "If-None-Match", tag)
	if again.Status != 304 || again.Body != "" {
		t.Errorf("again = %d %q", again.Status, again.Body)
	}
}

// A static file under its fingerprinted name is kept a year; under its
// plain name, or an old fingerprint, it is checked each time.
func TestFingerprint(t *testing.T) {
	base := start(t)
	r := sitetest.Send(t, "GET", base+"/static/app.000000000000.css", "", "") // redirects are not followed
	current := r.Header.Get("Location")
	if r.Status != 307 || !strings.HasPrefix(current, "/static/app.") || !strings.HasSuffix(current, ".css") {
		t.Fatalf("old fingerprint = %d %q", r.Status, current)
	}
	hashed := sitetest.Send(t, "GET", base+current, "", "")
	if hashed.Status != 200 || hashed.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("fingerprinted: %d %q", hashed.Status, hashed.Header.Get("Cache-Control"))
	}
	plain := sitetest.Send(t, "GET", base+"/static/app.css", "", "")
	if plain.Status != 200 || plain.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("plain: %d %q", plain.Status, plain.Header.Get("Cache-Control"))
	}
}
