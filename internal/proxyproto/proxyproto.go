// Package proxyproto reads the PROXY protocol header (versions 1 and 2)
// that load balancers such as HAProxy, AWS NLB or Traefik put before a TCP
// stream, so that the server sees the client's address.
//
// The header is read in the connection's own goroutine, on the first call
// to RemoteAddr, LocalAddr or Read, never in the Accept loop. Connections
// from addresses outside the trusted ranges, and connections without a
// header, are refused: the protocol forbids guessing.
package proxyproto

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Listener wraps a listener whose peers are PROXY protocol proxies.
type Listener struct {
	net.Listener
	// Trusted are the proxies' address ranges.
	Trusted []netip.Prefix
	// Timeout bounds the reading of the header. Zero means 5s.
	Timeout time.Duration
}

// Accept returns the next connection; its header is read later.
func (l *Listener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	timeout := l.Timeout
	if timeout == 0 {
		timeout = 5 * time.Second
	}
	return &Conn{Conn: c, trusted: l.Trusted, timeout: timeout}, nil
}

// Conn is a connection that starts with a PROXY header.
type Conn struct {
	net.Conn
	trusted []netip.Prefix
	timeout time.Duration

	once   sync.Once
	r      *bufio.Reader
	err    error
	remote net.Addr
	local  net.Addr
}

func (c *Conn) init() {
	c.once.Do(func() {
		c.remote, c.local = c.Conn.RemoteAddr(), c.Conn.LocalAddr()
		if !c.isTrusted(c.remote) {
			c.err = fmt.Errorf("proxyproto: connection from %v, which is not a trusted proxy", c.remote)
			c.Conn.Close()
			return
		}
		_ = c.Conn.SetReadDeadline(time.Now().Add(c.timeout))
		c.r = bufio.NewReaderSize(c.Conn, 256)
		h, err := ReadHeader(c.r)
		_ = c.Conn.SetReadDeadline(time.Time{})
		if err != nil {
			c.err = err
			c.Conn.Close()
			return
		}
		if h.Source.IsValid() {
			c.remote = net.TCPAddrFromAddrPort(h.Source)
			c.local = net.TCPAddrFromAddrPort(h.Dest)
		}
	})
}

func (c *Conn) isTrusted(a net.Addr) bool {
	ap, err := netip.ParseAddrPort(a.String())
	if err != nil {
		return false
	}
	ip := ap.Addr().Unmap()
	for _, p := range c.trusted {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// Read reads after the header.
func (c *Conn) Read(b []byte) (int, error) {
	c.init()
	if c.err != nil {
		return 0, c.err
	}
	return c.r.Read(b)
}

// RemoteAddr is the client address the proxy reported.
func (c *Conn) RemoteAddr() net.Addr {
	c.init()
	return c.remote
}

// LocalAddr is the address the client connected to, as the proxy reported.
func (c *Conn) LocalAddr() net.Addr {
	c.init()
	return c.local
}

// Header is a parsed PROXY header. Source and Dest are invalid for LOCAL
// connections (health checks from the proxy) and unknown families: the
// connection's own addresses then apply.
type Header struct {
	Version      int
	Source, Dest netip.AddrPort
}

var sigV2 = []byte("\r\n\r\n\x00\r\nQUIT\n")

// maxV2 bounds the address and TLV part of a version 2 header.
const maxV2 = 2048

// ErrNoHeader means the stream does not start with a PROXY header.
var ErrNoHeader = errors.New("proxyproto: no PROXY protocol header")

// ReadHeader reads one header from r, and nothing after it.
func ReadHeader(r *bufio.Reader) (Header, error) {
	start, err := r.Peek(5)
	if err != nil {
		return Header{}, fmt.Errorf("proxyproto: read header: %w", err)
	}
	if string(start) == "PROXY" {
		return readV1(r)
	}
	sig, err := r.Peek(len(sigV2))
	if err != nil || !bytes.Equal(sig, sigV2) {
		return Header{}, ErrNoHeader
	}
	return readV2(r)
}

// readV1 reads "PROXY TCP4 src dst sport dport\r\n" (at most 107 bytes).
func readV1(r *bufio.Reader) (Header, error) {
	var line []byte
	for len(line) < 107 {
		b, err := r.ReadByte()
		if err != nil {
			return Header{}, fmt.Errorf("proxyproto: read v1 header: %w", err)
		}
		line = append(line, b)
		if b == '\n' {
			break
		}
	}
	s, ok := strings.CutSuffix(string(line), "\r\n")
	if !ok {
		return Header{}, errors.New("proxyproto: v1 header too long or not ended by CRLF")
	}
	f := strings.Split(s, " ")
	if len(f) >= 2 && f[1] == "UNKNOWN" {
		return Header{Version: 1}, nil
	}
	if len(f) != 6 || (f[1] != "TCP4" && f[1] != "TCP6") {
		return Header{}, fmt.Errorf("proxyproto: malformed v1 header %q", s)
	}
	src, err1 := addrPort(f[2], f[4], f[1] == "TCP6")
	dst, err2 := addrPort(f[3], f[5], f[1] == "TCP6")
	if err := errors.Join(err1, err2); err != nil {
		return Header{}, fmt.Errorf("proxyproto: malformed v1 header %q: %w", s, err)
	}
	return Header{Version: 1, Source: src, Dest: dst}, nil
}

func addrPort(ip, port string, v6 bool) (netip.AddrPort, error) {
	a, err := netip.ParseAddr(ip)
	if err != nil || a.Is6() != v6 || a.Zone() != "" {
		return netip.AddrPort{}, fmt.Errorf("bad address %q", ip)
	}
	if port == "" || len(port) > 1 && port[0] == '0' {
		return netip.AddrPort{}, fmt.Errorf("bad port %q", port)
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPort{}, fmt.Errorf("bad port %q", port)
	}
	return netip.AddrPortFrom(a, uint16(p)), nil
}

func readV2(r *bufio.Reader) (Header, error) {
	var fixed [16]byte
	if _, err := io.ReadFull(r, fixed[:]); err != nil {
		return Header{}, fmt.Errorf("proxyproto: read v2 header: %w", err)
	}
	ver, cmd := fixed[12]>>4, fixed[12]&0xf
	fam, proto := fixed[13]>>4, fixed[13]&0xf
	n := int(binary.BigEndian.Uint16(fixed[14:]))
	if ver != 2 || cmd > 1 {
		return Header{}, fmt.Errorf("proxyproto: unsupported v2 version %d or command %d", ver, cmd)
	}
	if n > maxV2 {
		return Header{}, fmt.Errorf("proxyproto: v2 header of %d bytes is too long", n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return Header{}, fmt.Errorf("proxyproto: read v2 addresses: %w", err)
	}
	h := Header{Version: 2}
	if cmd == 0 || proto != 1 { // LOCAL, or not a stream: keep the real addresses
		return h, nil
	}
	switch fam {
	case 1: // IPv4
		if n < 12 {
			return Header{}, errors.New("proxyproto: v2 IPv4 addresses truncated")
		}
		h.Source = netip.AddrPortFrom(netip.AddrFrom4([4]byte(body[0:4])), binary.BigEndian.Uint16(body[8:]))
		h.Dest = netip.AddrPortFrom(netip.AddrFrom4([4]byte(body[4:8])), binary.BigEndian.Uint16(body[10:]))
	case 2: // IPv6
		if n < 36 {
			return Header{}, errors.New("proxyproto: v2 IPv6 addresses truncated")
		}
		h.Source = netip.AddrPortFrom(netip.AddrFrom16([16]byte(body[0:16])), binary.BigEndian.Uint16(body[32:]))
		h.Dest = netip.AddrPortFrom(netip.AddrFrom16([16]byte(body[16:32])), binary.BigEndian.Uint16(body[34:]))
	}
	return h, nil
}
