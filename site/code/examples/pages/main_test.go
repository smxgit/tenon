package main

import (
	"net/url"
	"regexp"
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

const htmx = "HX-Request"

// A normal request gets the whole page; htmx gets the component alone.
func TestLayoutAndFragment(t *testing.T) {
	base := start(t)
	r := sitetest.Send(t, "GET", base+"/hello/Ada", "", "")
	if r.Status != 200 || !strings.Contains(r.Body, "<html") || !strings.Contains(r.Body, "Hello, Ada!") ||
		!strings.Contains(r.Header.Get("Vary"), "HX-Request") {
		t.Errorf("full page = %d %v\n%s", r.Status, r.Header, r.Body)
	}
	for _, want := range []string{`<script src="/_assets/htmx-`, `rel="stylesheet" href="/static/app.`} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("no %s in the head:\n%s", want, r.Body)
		}
	}
	r = sitetest.Send(t, "GET", base+"/hello/Ada", "", "", htmx, "true")
	if r.Status != 200 || strings.Contains(r.Body, "<html") || strings.TrimSpace(r.Body) != "<h1>Hello, Ada!</h1>" {
		t.Errorf("fragment = %d %q", r.Status, r.Body)
	}
	r = sitetest.Send(t, "GET", base+"/hello/%3Cscript%3E", "", "")
	if strings.Contains(r.Body, "<script>") || !strings.Contains(r.Body, "&lt;script&gt;") {
		t.Errorf("not escaped:\n%s", r.Body)
	}
}

// The counter: a fragment and an event for htmx, a redirect otherwise.
func TestCounter(t *testing.T) {
	base := start(t)
	r := sitetest.Send(t, "POST", base+"/count", "", "", htmx, "true")
	if r.Status != 200 || !strings.Contains(r.Body, "Clicked 1 times") || strings.Contains(r.Body, "<html") ||
		r.Header.Get("HX-Trigger") != "counted" {
		t.Errorf("htmx count = %d %v %q", r.Status, r.Header, r.Body)
	}
	r = sitetest.Send(t, "POST", base+"/count", "", "")
	if r.Status != 303 || r.Header.Get("Location") != "/" {
		t.Errorf("plain count = %d %v", r.Status, r.Header)
	}
}

// The form comes back with 422; a good one redirects, as htmx expects.
func TestSubscribe(t *testing.T) {
	base := start(t)
	form := url.Values{"email": {"ada"}}.Encode()
	typ := "application/x-www-form-urlencoded"
	r := sitetest.Send(t, "POST", base+"/subscribe", typ, form, htmx, "true")
	if r.Status != 422 || !strings.Contains(r.Body, "Enter an email address") || !strings.Contains(r.Body, `value="ada"`) {
		t.Errorf("bad email = %d %s", r.Status, r.Body)
	}
	good := url.Values{"email": {"ada@example.com"}}.Encode()
	r = sitetest.Send(t, "POST", base+"/subscribe", typ, good, htmx, "true")
	if r.Header.Get("HX-Redirect") != "/thanks" {
		t.Errorf("htmx redirect = %d %v", r.Status, r.Header)
	}
	t.Logf("htmx redirect status %d", r.Status)
	r = sitetest.Send(t, "POST", base+"/subscribe", typ, good)
	if r.Status != 303 || r.Header.Get("Location") != "/thanks" {
		t.Errorf("redirect = %d %v", r.Status, r.Header)
	}
}

// Static files: a fingerprinted URL cached for a year, the plain one
// revalidated.
func TestAssets(t *testing.T) {
	base := start(t)
	_, page := sitetest.Get(t, base+"/")
	logo := regexp.MustCompile(`src="(/static/logo\.[0-9a-f]{12}\.svg)"`).FindStringSubmatch(page)
	if logo == nil {
		t.Fatalf("no fingerprinted logo in:\n%s", page)
	}
	r := sitetest.Send(t, "GET", base+logo[1], "", "")
	if r.Status != 200 || r.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("%s = %d %v", logo[1], r.Status, r.Header)
	}
	r = sitetest.Send(t, "GET", base+"/static/logo.svg", "", "")
	if r.Status != 200 || r.Header.Get("Cache-Control") != "no-cache" {
		t.Errorf("plain = %d %v", r.Status, r.Header)
	}
}

// Without JavaScript, the counter's button is in a form that posts.
func TestCounterWithoutJavaScript(t *testing.T) {
	_, page := sitetest.Get(t, start(t)+"/")
	if !strings.Contains(page, `<form method="post" action="/count"`) {
		t.Errorf("no plain form around the button:\n%s", page)
	}
}
