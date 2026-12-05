package security

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

func serve(t *testing.T, c HeadersConfig, r *http.Request) (*httptest.ResponseRecorder, string) {
	t.Helper()
	mw, err := Headers(c)
	if err != nil {
		t.Fatal(err)
	}
	var nonce string
	rec := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { nonce = Nonce(r.Context()) })).ServeHTTP(rec, r)
	return rec, nonce
}

func TestDefaultHeaders(t *testing.T) {
	rec, nonce := serve(t, HeadersConfig{HSTS: HSTSConfig{MaxAge: 8760 * time.Hour}}, httptest.NewRequest("GET", "/", nil))
	h := rec.Header()
	if !regexp.MustCompile(`^[A-Za-z0-9+/]{22}==$`).MatchString(nonce) {
		t.Fatalf("nonce = %q", nonce)
	}
	csp := h.Get("Content-Security-Policy")
	for _, part := range []string{"script-src 'self' 'nonce-" + nonce + "'", "frame-ancestors 'none'", "object-src 'none'"} {
		if !strings.Contains(csp, part) {
			t.Errorf("CSP lacks %q: %s", part, csp)
		}
	}
	if strings.Contains(csp, "unsafe") {
		t.Errorf("CSP allows unsafe sources: %s", csp)
	}
	for k, v := range map[string]string{
		"X-Content-Type-Options": "nosniff", "Referrer-Policy": "strict-origin-when-cross-origin",
		"Cross-Origin-Opener-Policy": "same-origin", "X-Frame-Options": "DENY",
	} {
		if h.Get(k) != v {
			t.Errorf("%s = %q", k, h.Get(k))
		}
	}
	if h.Get("Strict-Transport-Security") != "" {
		t.Error("HSTS sent over plain HTTP")
	}
	_, other := serve(t, HeadersConfig{}, httptest.NewRequest("GET", "/", nil))
	if other == nonce {
		t.Error("nonce reused")
	}
}

func TestHSTS(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.TLS = &tls.ConnectionState{}
	for _, c := range []struct {
		cfg  HSTSConfig
		want string
	}{
		{HSTSConfig{MaxAge: 8760 * time.Hour}, "max-age=31536000"},
		{HSTSConfig{MaxAge: time.Hour, IncludeSubdomains: true}, "max-age=3600; includeSubDomains"},
		{HSTSConfig{MaxAge: 2 * 8760 * time.Hour, IncludeSubdomains: true, Preload: true}, "max-age=63072000; includeSubDomains; preload"},
		{HSTSConfig{}, ""},
	} {
		rec, _ := serve(t, HeadersConfig{HSTS: c.cfg}, r)
		if got := rec.Header().Get("Strict-Transport-Security"); got != c.want {
			t.Errorf("%+v: %q, want %q", c.cfg, got, c.want)
		}
	}
	for _, bad := range []HSTSConfig{
		{MaxAge: -1},
		{Preload: true},
		{MaxAge: time.Hour, Preload: true, IncludeSubdomains: true},
		{MaxAge: 8760 * time.Hour, Preload: true},
	} {
		if _, err := Headers(HeadersConfig{HSTS: bad}); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func TestCustomAndOffCSP(t *testing.T) {
	rec, nonce := serve(t, HeadersConfig{CSP: "script-src 'nonce-{nonce}'; style-src 'nonce-{nonce}'"}, httptest.NewRequest("GET", "/", nil))
	if got := rec.Header().Get("Content-Security-Policy"); got != "script-src 'nonce-"+nonce+"'; style-src 'nonce-"+nonce+"'" {
		t.Errorf("CSP = %q", got)
	}
	rec, nonce = serve(t, HeadersConfig{CSP: "default-src 'self'"}, httptest.NewRequest("GET", "/", nil))
	if rec.Header().Get("Content-Security-Policy") != "default-src 'self'" || nonce != "" {
		t.Errorf("fixed CSP: %v %q", rec.Header(), nonce)
	}
	rec, _ = serve(t, HeadersConfig{CSP: "off"}, httptest.NewRequest("GET", "/", nil))
	if rec.Header().Get("Content-Security-Policy") != "" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Errorf("off: %v", rec.Header())
	}
	if _, err := Headers(HeadersConfig{CSP: "a\r\nX-Evil: 1"}); err == nil {
		t.Error("multi-line policy accepted")
	}
}

func TestCSRF(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	mw, err := CSRF(CSRFConfig{TrustedOrigins: []string{"https://partner.example"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		site, origin string
		code         int
	}{
		{"same-origin", "", 204},
		{"cross-site", "https://evil.example", 403},
		{"cross-site", "https://partner.example", 204},
	} {
		r := httptest.NewRequest("POST", "https://app.example/x", nil)
		r.Header.Set("Sec-Fetch-Site", c.site)
		if c.origin != "" {
			r.Header.Set("Origin", c.origin)
		}
		rec := httptest.NewRecorder()
		mw(ok).ServeHTTP(rec, r)
		if rec.Code != c.code {
			t.Errorf("%s %s = %d", c.site, c.origin, rec.Code)
		}
	}
	off, _ := CSRF(CSRFConfig{Off: true})
	r := httptest.NewRequest("POST", "/x", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	rec := httptest.NewRecorder()
	off(ok).ServeHTTP(rec, r)
	if rec.Code != 204 {
		t.Errorf("off = %d", rec.Code)
	}
	if _, err := CSRF(CSRFConfig{TrustedOrigins: []string{"not a url"}}); err == nil {
		t.Error("bad origin accepted")
	}
}

func TestNoHSTSForLocalHosts(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost:8443": false, "app.localhost": false, "LOCALHOST.": false, "127.0.0.1:8443": false, "[::1]:8443": false,
		"192.168.1.2": false, "app.example": true, "app.example:8443": true, "localhost.example": true,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.TLS, r.Host = &tls.ConnectionState{}, host
		rec, _ := serve(t, HeadersConfig{HSTS: HSTSConfig{MaxAge: time.Hour}}, r)
		if got := rec.Header().Get("Strict-Transport-Security") != ""; got != want {
			t.Errorf("%s: HSTS %v, want %v", host, got, want)
		}
	}
}
