package main

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
)

func start(t *testing.T) string {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL
}

// a.Use wraps everything, then the group, then the route.
func TestOrder(t *testing.T) {
	base := start(t)
	r := sitetest.Send(t, "GET", base+"/admin/stats", "", "")
	if got := strings.Join(r.Header.Values("X-Trace"), ", "); r.Status != 200 || got != "app, admin, route" {
		t.Errorf("X-Trace = %q (%d)", got, r.Status)
	}
	if r.Header.Get("X-Robots-Tag") != "noindex" {
		t.Errorf("no X-Robots-Tag on the group")
	}
	r = sitetest.Send(t, "GET", base+"/products", "", "")
	if got := strings.Join(r.Header.Values("X-Trace"), ", "); got != "app" || r.Header.Get("X-Robots-Tag") != "" {
		t.Errorf("/products: X-Trace %q, X-Robots-Tag %q", got, r.Header.Get("X-Robots-Tag"))
	}
}

// ETag and CacheControl: a second request with the ETag gets 304.
func TestETag(t *testing.T) {
	base := start(t)
	r := sitetest.Send(t, "GET", base+"/products", "", "")
	etag := r.Header.Get("ETag")
	if r.Status != 200 || etag == "" || r.Header.Get("Cache-Control") != "max-age=60" {
		t.Fatalf("first = %d %v", r.Status, r.Header)
	}
	r = sitetest.Send(t, "GET", base+"/products", "", "", "If-None-Match", etag)
	if r.Status != 304 || r.Body != "" {
		t.Errorf("revalidation = %d %q", r.Status, r.Body)
	}
	t.Logf("ETag %s", etag)
}
