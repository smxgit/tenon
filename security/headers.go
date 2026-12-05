// Package security holds Tenon's protections. tenon.App turns them on by
// default; turning one off is an explicit configuration value.
package security

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/smxgit/tenon/web"
)

// DefaultCSP is the Content-Security-Policy sent by default. {nonce} is
// replaced by a fresh value on every request: scripts and style elements
// written by the application carry it (nonce={ security.Nonce(ctx) }).
// Scripts from the same origin, such as htmx, need no nonce. eval is not
// allowed, so htmx features that build functions from attributes (hx-on,
// js: expressions) are off; everything else in htmx works.
const DefaultCSP = "default-src 'self'; script-src 'self' 'nonce-{nonce}'; " +
	"style-src 'self' 'nonce-{nonce}'; img-src 'self' data:; object-src 'none'; " +
	"base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// HeadersConfig configures [Headers]. It binds from the security section of
// the configuration.
type HeadersConfig struct {
	// CSP is the Content-Security-Policy, with {nonce} where the
	// per-request nonce goes. "off" sends none; empty means DefaultCSP.
	CSP string `cfg:"csp"`
	// HSTS configures Strict-Transport-Security, sent on TLS requests.
	HSTS HSTSConfig `cfg:"hsts"`
}

// localHost reports a host HSTS must not be sent for: localhost, which
// would force https on every other local server whatever its port, and
// IP literals, which browsers ignore.
func localHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if _, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return true
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// HSTSConfig configures Strict-Transport-Security.
type HSTSConfig struct {
	// MaxAge is how long browsers keep to HTTPS; 0 sends no header.
	MaxAge time.Duration `cfg:"max-age" default:"8760h"`
	// IncludeSubdomains extends the rule to every subdomain: only for
	// domains whose subdomains all serve HTTPS.
	IncludeSubdomains bool `cfg:"include-subdomains"`
	// Preload asks to be listed in browsers' preload lists; it needs
	// IncludeSubdomains and a max-age of at least a year.
	Preload bool `cfg:"preload"`
}

type nonceKey struct{}

// Nonce returns the CSP nonce of the request behind ctx, or "" when the
// Headers middleware did not run or the policy has no nonce.
func Nonce(ctx context.Context) string {
	n, _ := ctx.Value(nonceKey{}).(string)
	return n
}

// Headers returns a middleware that sets the security headers on every
// response: Content-Security-Policy with a per-request nonce,
// X-Content-Type-Options, Referrer-Policy, Cross-Origin-Opener-Policy,
// X-Frame-Options, and Strict-Transport-Security on https requests (TLS, or
// a trusted proxy reporting https; see web.ProxyHeaders).
func Headers(c HeadersConfig) (func(http.Handler) http.Handler, error) {
	policy := c.CSP
	switch strings.TrimSpace(policy) {
	case "":
		policy = DefaultCSP
	case "off":
		policy = ""
	}
	if strings.ContainsAny(policy, "\r\n") {
		return nil, errors.New("security.csp: the policy must fit on one line")
	}
	hasNonce := strings.Contains(policy, "{nonce}")
	hsts, err := c.HSTS.value()
	if err != nil {
		return nil, err
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
			h.Set("Cross-Origin-Opener-Policy", "same-origin")
			h.Set("X-Frame-Options", "DENY")
			if hsts != "" && (r.TLS != nil || web.IsHTTPS(r.Context())) && !localHost(r.Host) {
				h.Set("Strict-Transport-Security", hsts)
			}
			if policy == "" {
				next.ServeHTTP(w, r)
				return
			}
			if !hasNonce {
				h.Set("Content-Security-Policy", policy)
				next.ServeHTTP(w, r)
				return
			}
			n := newNonce()
			h.Set("Content-Security-Policy", strings.ReplaceAll(policy, "{nonce}", n))
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), nonceKey{}, n)))
		})
	}, nil
}

// newNonce returns 128 random bits in base64.
func newNonce() string {
	var b [16]byte
	rand.Read(b[:]) // never fails, per crypto/rand
	return base64.StdEncoding.EncodeToString(b[:])
}

func (c HSTSConfig) value() (string, error) {
	if c.MaxAge < 0 {
		return "", fmt.Errorf("security.hsts.max-age: %v is negative", c.MaxAge)
	}
	if c.MaxAge == 0 {
		if c.IncludeSubdomains || c.Preload {
			return "", errors.New("security.hsts: include-subdomains and preload need a max-age")
		}
		return "", nil
	}
	v := "max-age=" + strconv.FormatInt(int64(c.MaxAge/time.Second), 10)
	if c.IncludeSubdomains {
		v += "; includeSubDomains"
	}
	if c.Preload {
		if !c.IncludeSubdomains || c.MaxAge < 365*24*time.Hour {
			return "", errors.New("security.hsts.preload needs include-subdomains and a max-age of at least 8760h")
		}
		v += "; preload"
	}
	return v, nil
}

// CSRFConfig configures [CSRF].
type CSRFConfig struct {
	// Off turns cross-origin request protection off. Only for an
	// application that has another defence, such as tokens on every form.
	Off bool `cfg:"off"`
	// TrustedOrigins may send state-changing requests, such as
	// "https://app.example.com".
	TrustedOrigins []string `cfg:"trusted-origins"`
}

// CSRF returns a middleware that rejects cross-origin state-changing
// requests (POST, PUT, PATCH, DELETE) using Sec-Fetch-Site and Origin, with
// http.CrossOriginProtection. It needs no token, so htmx works as is.
func CSRF(c CSRFConfig) (func(http.Handler) http.Handler, error) {
	if c.Off {
		return func(next http.Handler) http.Handler { return next }, nil
	}
	p := http.NewCrossOriginProtection()
	for _, o := range c.TrustedOrigins {
		if err := p.AddTrustedOrigin(o); err != nil {
			return nil, fmt.Errorf("security.csrf.trusted-origins: %w", err)
		}
	}
	return p.Handler, nil
}
