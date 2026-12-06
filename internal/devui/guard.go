package devui

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/netip"
)

// refuse says why r may not reach the Dev UI, or "" when it may:
//   - the client is not on this machine (loopback);
//   - Host is not a loopback name with the proxy's port, as in a DNS
//     rebinding attack;
//   - a POST comes from another site, or lacks the page's token.
func (u *UI) refuse(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "the Dev UI answers only this machine"
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Unmap().IsLoopback() {
		return "the Dev UI answers only this machine"
	}
	name, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != u.port || (name != "localhost" && name != "127.0.0.1" && name != "::1") {
		return "the Dev UI answers only requests for localhost:" + u.port
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return ""
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		if site != "same-origin" {
			return "cross-site request refused"
		}
	} else if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+r.Host {
		return "cross-site request refused"
	}
	if subtle.ConstantTimeCompare([]byte(r.PostFormValue("token")), []byte(u.token)) != 1 {
		return "missing or wrong token: reload the page"
	}
	return ""
}
