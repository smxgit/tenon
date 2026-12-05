// Package forwarded resolves the client of a request that went through
// trusted proxies, from Forwarded (RFC 7239) or X-Forwarded-* headers.
//
// Headers are read only when the connection comes from a trusted proxy, and
// only in the one format the configuration names: a proxy that writes
// X-Forwarded-For usually passes a client's own Forwarded header through,
// so guessing the format would let clients choose their address.
package forwarded

import (
	"net/http"
	"net/netip"
	"strings"
)

// Format is the header family the proxies write.
type Format string

// Formats.
const (
	XForwarded Format = "x-forwarded" // X-Forwarded-For, -Proto, -Host
	Forwarded  Format = "forwarded"   // RFC 7239
	None       Format = "none"        // ignore forwarding headers
)

// maxHops bounds the entries read from a header.
const maxHops = 32

// Info is what is known of the client.
type Info struct {
	// Client is the client address: the rightmost untrusted hop, or the
	// connection peer. Invalid when the peer is not an IP (unix socket).
	Client netip.Addr
	// HTTPS reports a TLS connection, or a trusted proxy saying the client
	// used https.
	HTTPS bool
	// Host is the host the client asked for, as a trusted proxy reports it;
	// empty otherwise.
	Host string
}

// Resolver resolves requests for a set of trusted proxies.
type Resolver struct {
	trusted []netip.Prefix
	format  Format
}

// New returns a resolver. An empty format means XForwarded.
func New(trusted []netip.Prefix, format Format) (*Resolver, bool) {
	switch format {
	case "":
		format = XForwarded
	case XForwarded, Forwarded, None:
	default:
		return nil, false
	}
	return &Resolver{trusted: trusted, format: format}, true
}

func (rs *Resolver) isTrusted(a netip.Addr) bool {
	if !a.IsValid() {
		return false
	}
	a = a.Unmap()
	for _, p := range rs.trusted {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// Resolve returns what the request says of its client.
func (rs *Resolver) Resolve(r *http.Request) Info {
	info := Info{HTTPS: r.TLS != nil}
	peer := peerAddr(r.RemoteAddr)
	info.Client = peer
	if rs.format == None || !rs.isTrusted(peer) {
		return info
	}
	var hops []netip.Addr
	var proto, host string
	switch rs.format {
	case XForwarded:
		hops = parseXFF(r.Header.Values("X-Forwarded-For"))
		proto = last(r.Header.Values("X-Forwarded-Proto"))
		host = last(r.Header.Values("X-Forwarded-Host"))
	case Forwarded:
		elems := Parse(strings.Join(r.Header.Values("Forwarded"), ","))
		for _, e := range elems {
			hops = append(hops, e.For)
		}
		if n := len(elems); n > 0 {
			proto, host = elems[n-1].Proto, elems[n-1].Host
		}
	}
	// Walk from the nearest hop: the client is the first address that is
	// not a trusted proxy. An unreadable hop stops the walk at the last
	// address known.
	client := peer
	for i := len(hops) - 1; i >= 0 && rs.isTrusted(client); i-- {
		if !hops[i].IsValid() {
			break
		}
		client = hops[i].Unmap()
	}
	info.Client = client
	switch strings.ToLower(proto) {
	case "https":
		info.HTTPS = true
	case "http":
		info.HTTPS = r.TLS != nil
	}
	if validHost(host) {
		info.Host = host
	}
	return info
}

func peerAddr(remote string) netip.Addr {
	if ap, err := netip.ParseAddrPort(remote); err == nil {
		return ap.Addr().Unmap()
	}
	if a, err := netip.ParseAddr(remote); err == nil {
		return a.Unmap()
	}
	return netip.Addr{}
}

// last returns the rightmost comma-separated value of a header.
func last(values []string) string {
	if len(values) == 0 {
		return ""
	}
	v := values[len(values)-1]
	if i := strings.LastIndexByte(v, ','); i >= 0 {
		v = v[i+1:]
	}
	return strings.TrimSpace(v)
}

// parseXFF reads X-Forwarded-For values, left (client) to right; unreadable
// entries are kept as invalid addresses.
func parseXFF(values []string) []netip.Addr {
	var out []netip.Addr
	for _, v := range values {
		for part := range strings.SplitSeq(v, ",") {
			out = append(out, parseNode(strings.TrimSpace(part)))
			if len(out) > maxHops {
				out = out[1:] // the nearest hops are the ones that count
			}
		}
	}
	return out
}

// parseNode reads an address with an optional port: 192.0.2.1,
// 192.0.2.1:80, 2001:db8::1, [2001:db8::1]:80.
func parseNode(s string) netip.Addr {
	if a, err := netip.ParseAddr(s); err == nil {
		return a
	}
	if ap, err := netip.ParseAddrPort(s); err == nil {
		return ap.Addr()
	}
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		if a, err := netip.ParseAddr(s[1 : len(s)-1]); err == nil && a.Is6() {
			return a
		}
	}
	return netip.Addr{}
}

// validHost accepts a host[:port] made of the characters a host name or an
// IP literal uses, so that it can be used as the request host.
func validHost(h string) bool {
	if h == "" || len(h) > 255 {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			c == '.' || c == '-' || c == ':' || c == '[' || c == ']' || c == '_') {
			return false
		}
	}
	return true
}

// Element is one forwarded-element of a Forwarded header.
type Element struct {
	For   netip.Addr // invalid for "unknown", obfuscated or bad nodes
	Proto string
	Host  string
}

// Parse reads a Forwarded header value (RFC 7239). Elements that do not
// parse are kept with an invalid For, so that they stop the walk.
func Parse(v string) []Element {
	var out []Element
	for len(v) > 0 {
		var e Element
		var bad bool
		e, v, bad = parseElement(v)
		if bad {
			// Skip to the next element.
			if i := strings.IndexByte(v, ','); i >= 0 {
				v = v[i+1:]
			} else {
				v = ""
			}
			e = Element{}
		}
		out = append(out, e)
		if len(out) > maxHops {
			out = out[1:]
		}
	}
	return out
}

// parseElement reads pairs until a comma or the end, and returns the rest
// after the comma.
func parseElement(v string) (Element, string, bool) {
	var e Element
	seen := map[string]bool{}
	for {
		v = strings.TrimLeft(v, " \t")
		if v == "" {
			return e, "", false
		}
		if v[0] == ',' {
			return e, v[1:], false
		}
		if v[0] == ';' {
			v = v[1:]
			continue
		}
		eq := strings.IndexByte(v, '=')
		if eq <= 0 {
			return e, v, true
		}
		key := strings.ToLower(strings.TrimSpace(v[:eq]))
		if !isToken(key) {
			return e, v, true
		}
		v = v[eq+1:]
		var val string
		if strings.HasPrefix(v, `"`) {
			var ok bool
			val, v, ok = quoted(v)
			if !ok {
				return e, v, true
			}
		} else {
			end := strings.IndexAny(v, ";, \t")
			if end < 0 {
				end = len(v)
			}
			val, v = v[:end], v[end:]
			if !isToken(val) {
				return e, v, true
			}
		}
		if seen[key] { // a parameter appears once per element
			return e, v, true
		}
		seen[key] = true
		switch key {
		case "for":
			e.For = parseNode(val)
		case "proto":
			e.Proto = val
		case "host":
			e.Host = val
		}
	}
}

// quoted reads a quoted-string at the start of v.
func quoted(v string) (string, string, bool) {
	var b strings.Builder
	for i := 1; i < len(v); i++ {
		switch c := v[i]; c {
		case '\\':
			if i+1 == len(v) {
				return "", "", false
			}
			i++
			b.WriteByte(v[i])
		case '"':
			return b.String(), v[i+1:], true
		default:
			if c < 0x20 && c != '\t' || c == 0x7f {
				return "", "", false
			}
			b.WriteByte(c)
		}
	}
	return "", "", false
}

func isToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte(`"(),/:;<=>?@[\]{}`, c) >= 0 && c != ':' && c != '/' && c != '[' && c != ']' {
			return false
		}
	}
	return true
}
