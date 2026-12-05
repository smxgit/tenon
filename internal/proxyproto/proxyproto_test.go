package proxyproto

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func v2(cmd, fam byte, body []byte) []byte {
	b := append([]byte{}, sigV2...)
	b = append(b, 0x20|cmd, fam)
	b = binary.BigEndian.AppendUint16(b, uint16(len(body)))
	return append(b, body...)
}

func TestReadHeader(t *testing.T) {
	ipv4 := []byte{198, 51, 100, 7, 10, 0, 0, 1, 0x30, 0x39, 0x01, 0xbb}
	ipv6 := append(netip.MustParseAddr("2001:db8::5").AsSlice(), netip.MustParseAddr("2001:db8::1").AsSlice()...)
	ipv6 = append(ipv6, 0, 80, 1, 187)
	for name, c := range map[string]struct {
		in   []byte
		src  string
		rest string
		err  string
	}{
		"v1 tcp4":       {[]byte("PROXY TCP4 198.51.100.7 10.0.0.1 12345 443\r\nGET /"), "198.51.100.7:12345", "GET /", ""},
		"v1 tcp6":       {[]byte("PROXY TCP6 2001:db8::5 2001:db8::1 80 443\r\nx"), "[2001:db8::5]:80", "x", ""},
		"v1 unknown":    {[]byte("PROXY UNKNOWN\r\nx"), "invalid AddrPort", "x", ""},
		"v1 family":     {[]byte("PROXY TCP4 2001:db8::5 10.0.0.1 1 2\r\n"), "", "", "malformed"},
		"v1 port":       {[]byte("PROXY TCP4 1.2.3.4 10.0.0.1 99999 2\r\n"), "", "", "malformed"},
		"v1 leading 0":  {[]byte("PROXY TCP4 1.2.3.4 10.0.0.1 080 2\r\n"), "", "", "malformed"},
		"v1 no crlf":    {[]byte("PROXY TCP4 1.2.3.4 10.0.0.1 1 2\n"), "", "", "CRLF"},
		"v1 too long":   {[]byte("PROXY " + strings.Repeat("A", 200)), "", "", "too long"},
		"v2 ipv4":       {append(v2(1, 0x11, ipv4), "rest"...), "198.51.100.7:12345", "rest", ""},
		"v2 ipv6":       {append(v2(1, 0x21, ipv6), 'z'), "[2001:db8::5]:80", "z", ""},
		"v2 tlvs":       {append(v2(1, 0x11, append(ipv4, 1, 0, 2, 'h', '2')), 'z'), "198.51.100.7:12345", "z", ""},
		"v2 local":      {append(v2(0, 0x00, nil), 'z'), "invalid AddrPort", "z", ""},
		"v2 udp":        {append(v2(1, 0x12, ipv4), 'z'), "invalid AddrPort", "z", ""},
		"v2 truncated":  {v2(1, 0x11, ipv4[:5]), "", "", "truncated"},
		"v2 bad cmd":    {v2(7, 0x11, ipv4), "", "", "unsupported"},
		"v2 huge":       {v2(1, 0x11, make([]byte, 3000)), "", "", "too long"},
		"v2 short body": {v2(1, 0x11, ipv4)[:20], "", "", "read v2 addresses"},
		"no header":     {[]byte("GET / HTTP/1.1\r\n"), "", "", "no PROXY"},
	} {
		t.Run(name, func(t *testing.T) {
			r := bufio.NewReader(bytes.NewReader(c.in))
			h, err := ReadHeader(r)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if h.Source.String() != c.src {
				t.Errorf("source %v, want %s", h.Source, c.src)
			}
			rest, _ := io.ReadAll(r)
			if string(rest) != c.rest {
				t.Errorf("rest %q, want %q", rest, c.rest)
			}
		})
	}
}

func listen(t *testing.T, trusted string) *Listener {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return &Listener{Listener: ln, Trusted: []netip.Prefix{netip.MustParsePrefix(trusted)}, Timeout: 200 * time.Millisecond}
}

func TestListener(t *testing.T) {
	l := listen(t, "127.0.0.0/8")
	go func() {
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			return
		}
		defer c.Close()
		c.Write([]byte("PROXY TCP4 198.51.100.7 10.0.0.1 12345 443\r\nhello"))
		time.Sleep(100 * time.Millisecond)
	}()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := c.RemoteAddr().String(); got != "198.51.100.7:12345" {
		t.Fatalf("RemoteAddr = %s", got)
	}
	if got := c.LocalAddr().String(); got != "10.0.0.1:443" {
		t.Fatalf("LocalAddr = %s", got)
	}
	buf := make([]byte, 5)
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "hello" {
		t.Fatalf("Read = %q %v", buf, err)
	}
}

func TestListenerRefuses(t *testing.T) {
	for name, c := range map[string]struct {
		trusted, send string
	}{
		"untrusted peer": {"10.0.0.0/8", "PROXY TCP4 198.51.100.7 10.0.0.1 1 2\r\n"},
		"no header":      {"127.0.0.0/8", "GET / HTTP/1.1\r\n\r\n"},
		"silent peer":    {"127.0.0.0/8", ""},
	} {
		t.Run(name, func(t *testing.T) {
			l := listen(t, c.trusted)
			go func() {
				conn, err := net.Dial("tcp", l.Addr().String())
				if err != nil {
					return
				}
				defer conn.Close()
				conn.Write([]byte(c.send))
				time.Sleep(time.Second)
			}()
			conn, err := l.Accept()
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			start := time.Now()
			if _, err := conn.Read(make([]byte, 1)); err == nil {
				t.Fatal("connection accepted")
			}
			if time.Since(start) > 800*time.Millisecond {
				t.Fatal("header timeout not applied")
			}
		})
	}
}

func FuzzReadHeader(f *testing.F) {
	f.Add([]byte("PROXY TCP4 1.2.3.4 5.6.7.8 1 2\r\n"))
	f.Add(v2(1, 0x11, []byte{1, 2, 3, 4, 5, 6, 7, 8, 0, 1, 0, 2}))
	f.Add(v2(1, 0x21, make([]byte, 36)))
	f.Fuzz(func(t *testing.T, in []byte) {
		r := bufio.NewReader(bytes.NewReader(in))
		h, err := ReadHeader(r)
		if err != nil {
			return
		}
		if h.Source.IsValid() != h.Dest.IsValid() {
			t.Fatalf("half an address: %+v", h)
		}
		consumed := len(in) - r.Buffered()
		if consumed < 0 || consumed > 16+maxV2 && h.Version == 2 || consumed > 107 && h.Version == 1 {
			t.Fatalf("read %d bytes for a v%d header", consumed, h.Version)
		}
	})
}
