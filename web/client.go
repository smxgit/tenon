package web

import (
	"context"
	"fmt"
	"net/http"
	"net/netip"

	"github.com/smxgit/tenon/internal/forwarded"
)

type clientKey struct{}

// ProxyHeaders returns a middleware that resolves the client of each
// request: [ClientIP], [IsHTTPS], and r.RemoteAddr and r.Host rewritten to
// the client's. Forwarding headers are read only from connections whose
// address is in trusted, and only in format: "x-forwarded" (the default:
// X-Forwarded-For, -Proto, -Host), "forwarded" (RFC 7239) or "none".
// tenon.App installs it from server.trusted-proxies and server.proxy-headers.
func ProxyHeaders(trusted []netip.Prefix, format string) (Middleware, error) {
	rs, ok := forwarded.New(trusted, forwarded.Format(format))
	if !ok {
		return nil, fmt.Errorf("web: unknown proxy header format %q: use x-forwarded, forwarded or none", format)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			info := rs.Resolve(r)
			r = r.WithContext(context.WithValue(r.Context(), clientKey{}, info))
			if info.Client.IsValid() {
				r.RemoteAddr = netip.AddrPortFrom(info.Client, 0).String()
			}
			if info.Host != "" {
				r.Host = info.Host
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

// ClientIP returns the client address of the request behind ctx, through
// trusted proxies. It is invalid when [ProxyHeaders] did not run or the
// connection is not over IP (unix socket).
func ClientIP(ctx context.Context) netip.Addr {
	info, _ := ctx.Value(clientKey{}).(forwarded.Info)
	return info.Client
}

// IsHTTPS reports whether the client used https: a TLS connection, or a
// trusted proxy that says so.
func IsHTTPS(ctx context.Context) bool {
	info, _ := ctx.Value(clientKey{}).(forwarded.Info)
	return info.HTTPS
}
