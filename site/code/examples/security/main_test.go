package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
)

func start(t *testing.T, o sitetest.Options) *sitetest.App {
	t.Helper()
	o.Assets = assets
	app, err := sitetest.Launch(t, wire, o)
	if err != nil {
		t.Fatal(err)
	}
	return app
}

// prod runs the production profile behind a proxy, over plain HTTP.
var prod = sitetest.Options{
	Env:  []string{"TENON_PROFILE=prod"},
	Keys: []string{"server.tls.mode=off", "server.trusted-proxies=127.0.0.1/32"},
}

// Every answer carries the security headers, and the CSP's nonce is the
// one the page's script carries.
func TestHeaders(t *testing.T) {
	r := sitetest.Send(t, "GET", start(t, sitetest.Options{}).URL+"/", "", "")
	for k, v := range map[string]string{
		"X-Content-Type-Options":     "nosniff",
		"Referrer-Policy":            "strict-origin-when-cross-origin",
		"Cross-Origin-Opener-Policy": "same-origin",
		"X-Frame-Options":            "DENY",
	} {
		if got := r.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	csp := r.Header.Get("Content-Security-Policy")
	m := regexp.MustCompile(`script-src 'self' 'nonce-([^']+)'`).FindStringSubmatch(csp)
	if m == nil || !strings.Contains(r.Body, `<script nonce="`+m[1]+`">`) {
		t.Errorf("CSP %q and page:\n%s", csp, r.Body)
	}
	if strings.Contains(csp, "{nonce}") {
		t.Errorf("nonce not replaced: %q", csp)
	}
	r2 := sitetest.Send(t, "GET", start(t, sitetest.Options{}).URL+"/", "", "")
	if r2.Header.Get("Content-Security-Policy") == csp {
		t.Error("the nonce did not change between requests")
	}
}

// A form posted from another site is refused; the same site and a trusted
// origin pass.
func TestCrossOrigin(t *testing.T) {
	base := start(t, sitetest.Options{}).URL
	form := "application/x-www-form-urlencoded"
	cases := []struct {
		name   string
		header []string
		want   int
	}{
		{"same site", []string{"Sec-Fetch-Site", "same-origin"}, 303},
		{"other site", []string{"Sec-Fetch-Site", "cross-site"}, 403},
		{"other origin, old browser", []string{"Origin", "https://evil.example"}, 403},
		{"trusted origin", []string{"Sec-Fetch-Site", "cross-site", "Origin", "https://admin.example.com"}, 303},
		{"no browser headers (curl)", nil, 303},
	}
	for _, c := range cases {
		r := sitetest.Send(t, "POST", base+"/notes", form, "text=hi", c.header...)
		if r.Status != c.want {
			t.Errorf("%s: %d, want %d (%s)", c.name, r.Status, c.want, r.Body)
		}
	}
}

// The session lives in a cookie only the server reads; in production it
// is __Host-session, sent over HTTPS only.
func TestSessionCookie(t *testing.T) {
	for _, c := range []struct {
		name, cookie string
		secure       bool
		o            sitetest.Options
	}{
		{"dev", "session", false, sitetest.Options{}},
		{"prod", "__Host-session", true, prod},
	} {
		r := sitetest.Send(t, "GET", start(t, c.o).URL+"/", "", "")
		var ck *http.Cookie
		for _, k := range (&http.Response{Header: r.Header}).Cookies() {
			if k.Name == c.cookie {
				ck = k
			}
		}
		if ck == nil {
			t.Fatalf("%s: no %s cookie in %v", c.name, c.cookie, r.Header["Set-Cookie"])
		}
		if !ck.HttpOnly || ck.SameSite != http.SameSiteLaxMode || ck.Secure != c.secure || ck.Path != "/" {
			t.Errorf("%s: cookie %+v", c.name, ck)
		}
		if r.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control = %q", c.name, r.Header.Get("Cache-Control"))
		}
	}
}

// The session keeps values between requests of the same browser.
func TestSessionValues(t *testing.T) {
	b := sitetest.NewBrowser(t)
	base := start(t, sitetest.Options{}).URL
	for want := 1; want <= 3; want++ {
		_, body := b.Get(t, base+"/")
		if !strings.Contains(body, "Visits in this session: "+string(rune('0'+want))) {
			t.Fatalf("visit %d:\n%s", want, body)
		}
	}
}
