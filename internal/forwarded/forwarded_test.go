package forwarded

import (
	"crypto/tls"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

var trusted = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("2001:db8:ffff::/48")}

func TestResolveXForwarded(t *testing.T) {
	rs, _ := New(trusted, "")
	for name, c := range map[string]struct {
		peer   string
		hdr    map[string]string
		client string
		https  bool
		host   string
	}{
		"direct":           {"203.0.113.9:5000", map[string]string{"X-Forwarded-For": "1.2.3.4", "X-Forwarded-Proto": "https"}, "203.0.113.9", false, ""},
		"one proxy":        {"10.0.0.2:80", map[string]string{"X-Forwarded-For": "198.51.100.7", "X-Forwarded-Proto": "https", "X-Forwarded-Host": "app.example"}, "198.51.100.7", true, "app.example"},
		"spoofed left":     {"10.0.0.2:80", map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.7"}, "198.51.100.7", false, ""},
		"two proxies":      {"10.0.0.2:80", map[string]string{"X-Forwarded-For": "198.51.100.7, 10.1.1.1"}, "198.51.100.7", false, ""},
		"all trusted":      {"10.0.0.2:80", map[string]string{"X-Forwarded-For": "10.9.9.9"}, "10.9.9.9", false, ""},
		"garbage stops":    {"10.0.0.2:80", map[string]string{"X-Forwarded-For": "198.51.100.7, nonsense"}, "10.0.0.2", false, ""},
		"ipv6 with port":   {"[2001:db8:ffff::1]:443", map[string]string{"X-Forwarded-For": "[2001:db8:1::5]:1234"}, "2001:db8:1::5", false, ""},
		"mapped peer":      {"[::ffff:10.0.0.2]:80", map[string]string{"X-Forwarded-For": "198.51.100.7"}, "198.51.100.7", false, ""},
		"bad host ignored": {"10.0.0.2:80", map[string]string{"X-Forwarded-Host": "evil.example/<x>"}, "10.0.0.2", false, ""},
		"proto list last":  {"10.0.0.2:80", map[string]string{"X-Forwarded-Proto": "http, https"}, "10.0.0.2", true, ""},
		"no headers":       {"10.0.0.2:80", nil, "10.0.0.2", false, ""},
		"unix socket":      {"@", map[string]string{"X-Forwarded-For": "198.51.100.7"}, "invalid IP", false, ""},
		"forwarded unused": {"10.0.0.2:80", map[string]string{"Forwarded": "for=6.6.6.6"}, "10.0.0.2", false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = c.peer
			for k, v := range c.hdr {
				r.Header.Set(k, v)
			}
			got := rs.Resolve(r)
			if got.Client.String() != c.client || got.HTTPS != c.https || got.Host != c.host {
				t.Fatalf("got %v %v %q, want %s %v %q", got.Client, got.HTTPS, got.Host, c.client, c.https, c.host)
			}
		})
	}
}

func TestResolveForwarded(t *testing.T) {
	rs, _ := New(trusted, Forwarded)
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.2:80"
	r.Header.Add("Forwarded", `for=6.6.6.6, for="[2001:db8:1::5]:4711";proto=https;host=app.example`)
	r.Header.Set("X-Forwarded-For", "7.7.7.7")
	got := rs.Resolve(r)
	if got.Client.String() != "2001:db8:1::5" || !got.HTTPS || got.Host != "app.example" {
		t.Fatalf("%+v", got)
	}
	r.TLS = &tls.ConnectionState{}
	r.Header.Set("Forwarded", "for=unknown;proto=http")
	if got := rs.Resolve(r); got.Client.String() != "10.0.0.2" || !got.HTTPS {
		t.Fatalf("unknown node / TLS peer: %+v", got)
	}
	none, _ := New(trusted, None)
	if got := none.Resolve(r); got.Client.String() != "10.0.0.2" {
		t.Fatalf("none: %+v", got)
	}
	if _, ok := New(nil, "auto"); ok {
		t.Fatal("unknown format accepted")
	}
}

func TestParse(t *testing.T) {
	got := Parse(`For="[2001:db8:cafe::17]:4711";Proto=https, for=192.0.2.60;proto=http;by=203.0.113.43, for=_hidden, garbage;;, for=1.2.3.4;for=5.6.7.8, for="\"x"`)
	want := []string{"2001:db8:cafe::17", "192.0.2.60", "invalid IP", "invalid IP", "invalid IP", "invalid IP"}
	if len(got) != len(want) {
		t.Fatalf("%d elements: %+v", len(got), got)
	}
	for i, w := range want {
		if got[i].For.String() != w {
			t.Errorf("%d: %v, want %s", i, got[i].For, w)
		}
	}
	if got[0].Proto != "https" || got[1].Proto != "http" {
		t.Errorf("protos %q %q", got[0].Proto, got[1].Proto)
	}
}

func TestManyHopsKeepsNearest(t *testing.T) {
	rs, _ := New(trusted, XForwarded)
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.2:80"
	r.Header.Set("X-Forwarded-For", strings.Repeat("6.6.6.6, ", 100)+"198.51.100.7")
	if got := rs.Resolve(r); got.Client.String() != "198.51.100.7" {
		t.Fatalf("%v", got.Client)
	}
}

func FuzzResolve(f *testing.F) {
	f.Add(`for=192.0.2.1;proto=https`, "1.2.3.4, 10.0.0.1", "https")
	f.Add(`for="[::1]:80", for="\\`, "[::1]:5", "http")
	f.Fuzz(func(t *testing.T, fwd, xff, proto string) {
		for _, format := range []Format{Forwarded, XForwarded} {
			rs, _ := New(trusted, format)
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "10.0.0.2:80"
			r.Header["Forwarded"] = []string{fwd}
			r.Header["X-Forwarded-For"] = []string{xff}
			r.Header["X-Forwarded-Proto"] = []string{proto}
			r.Header["X-Forwarded-Host"] = []string{fwd}
			info := rs.Resolve(r)
			if !info.Client.IsValid() {
				t.Fatal("client lost: the peer is always a fallback")
			}
			if info.Host != "" && !validHost(info.Host) {
				t.Fatalf("host %q", info.Host)
			}
		}
	})
}
