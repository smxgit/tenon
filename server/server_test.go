package server

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/localca"
)

var discard = slog.New(slog.DiscardHandler)

// defaults mirrors the struct tag defaults, as config.Bind would set them.
func defaults() Config {
	return Config{
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 120 * time.Second, MaxHeaderBytes: 65536,
	}
}

func ok(http.ResponseWriter, *http.Request) {}

func TestNewValidation(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	tests := []struct {
		name     string
		mutate   func(c *Config)
		env      Env
		wantAddr string
		wantErr  string
	}{
		{"no mode outside dev", nil, Env{}, "", "server.tls.mode is required"},
		{"no mode in dev", nil, Env{Dev: true}, "localhost:8080", ""},
		{"no mode in dev, PORT", nil, Env{Dev: true, Port: "3000"}, "", "limited to loopback"},
		{"no mode in dev, public addr", func(c *Config) { c.Addr = ":8080" }, Env{Dev: true}, "", "limited to loopback"},
		{"no mode in dev, 127.0.0.1", func(c *Config) { c.Addr = "127.0.0.1:9000" }, Env{Dev: true}, "127.0.0.1:9000", ""},
		{"off without proxies", func(c *Config) { c.TLS.Mode = TLSOff }, Env{}, "", "needs server.trusted-proxies"},
		{"off with proxies", func(c *Config) { c.TLS.Mode = TLSOff; c.TrustedProxies = proxies }, Env{}, ":8080", ""},
		{"off with PORT", func(c *Config) { c.TLS.Mode = TLSOff; c.TrustedProxies = proxies }, Env{Port: "3000"}, ":3000", ""},
		{"off in dev", func(c *Config) { c.TLS.Mode = TLSOff }, Env{Dev: true}, ":8080", ""},
		{"files without paths", func(c *Config) { c.TLS.Mode = TLSFiles }, Env{}, "", "needs server.tls.cert-file"},
		{"files missing", func(c *Config) { c.TLS = TLSConfig{Mode: TLSFiles, CertFile: "/nope.pem", KeyFile: "/nope.key"} }, Env{}, "", "TLS file"},
		{"proxy protocol alone", func(c *Config) { c.TLS.Mode = TLSOff; c.ProxyProtocol = true }, Env{Dev: true}, "", "needs server.trusted-proxies"},
		{"bad proxy headers", func(c *Config) { c.TLS.Mode = TLSOff; c.ProxyHeaders = "auto" }, Env{Dev: true}, "", "unknown server.proxy-headers"},
		{"acme without domains", func(c *Config) { c.TLS.Mode = "acme" }, Env{}, "", "needs server.domains"},
		{"unknown mode", func(c *Config) { c.TLS.Mode = "bogus" }, Env{}, "", `unknown server.tls.mode "bogus"`},
		{"zero timeout", func(c *Config) { c.TLS.Mode = TLSOff; c.ReadHeaderTimeout = 0 }, Env{Dev: true}, "", "timeouts must be positive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := defaults()
			if tt.mutate != nil {
				tt.mutate(&cfg)
			}
			s, err := New(cfg, tt.env, http.HandlerFunc(ok), discard)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if s.addr != tt.wantAddr {
				t.Fatalf("addr = %q, want %q", s.addr, tt.wantAddr)
			}
		})
	}
}

func TestServerTimeoutsApplied(t *testing.T) {
	cfg := defaults()
	cfg.TLS.Mode = TLSOff
	s, err := New(cfg, Env{Dev: true}, http.HandlerFunc(ok), discard)
	if err != nil {
		t.Fatal(err)
	}
	if s.srv.ReadHeaderTimeout != 5*time.Second || s.srv.MaxHeaderBytes != 65536 || s.srv.IdleTimeout != 120*time.Second {
		t.Fatalf("http.Server = %+v", s.srv)
	}
}

// writeCert creates a self-signed ECDSA certificate for 127.0.0.1.
func writeCert(t *testing.T) (certFile, keyFile string, pool *x509.CertPool) {
	t.Helper()
	return writeCertNamed(t, "tenon test")
}

func writeCertNamed(t *testing.T, name string) (certFile, keyFile string, pool *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: name},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool = x509.NewCertPool()
	pool.AddCert(cert)
	return certFile, keyFile, pool
}

func TestFilesModeServesTLS(t *testing.T) {
	certFile, keyFile, pool := writeCert(t)
	cfg := defaults()
	cfg.Addr = "127.0.0.1:0"
	cfg.TLS = TLSConfig{Mode: TLSFiles, CertFile: certFile, KeyFile: keyFile}
	s, err := New(cfg, Env{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.Proto)
	}), discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve() }()

	client := &http.Client{Transport: &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: pool},
		ForceAttemptHTTP2: true,
	}}
	resp, err := client.Get("https://" + s.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "HTTP/2.0" || resp.TLS == nil {
		t.Fatalf("proto = %q, tls = %v", body, resp.TLS != nil)
	}

	old := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: pool, MaxVersion: tls.VersionTLS11, MinVersion: tls.VersionTLS10,
	}}}
	if _, err := old.Get("https://" + s.Addr().String() + "/"); err == nil {
		t.Fatal("TLS 1.1 accepted")
	}

	if err := s.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Serve after shutdown: %v", err)
	}
}

func TestShutdownWaitsForInFlightRequests(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	cfg := defaults()
	cfg.Addr = "127.0.0.1:0"
	s, err := New(cfg, Env{Dev: true}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		io.WriteString(w, "finished")
	}), discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	go s.Serve()

	got := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + s.Addr().String() + "/")
		if err != nil {
			got <- err.Error()
			return
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		got <- string(b)
	}()
	<-started

	shut := make(chan error, 1)
	go func() { shut <- s.Shutdown(context.Background()) }()
	select {
	case err := <-shut:
		t.Fatalf("Shutdown returned before the request finished: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if body := <-got; body != "finished" {
		t.Fatalf("in-flight request got %q", body)
	}
	if err := <-shut; err != nil {
		t.Fatal(err)
	}
}

func TestListenErrors(t *testing.T) {
	cfg := defaults()
	cfg.Addr = "127.0.0.1:0"
	a, _ := New(cfg, Env{Dev: true}, http.HandlerFunc(ok), discard)
	if err := a.Listen(); err != nil {
		t.Fatal(err)
	}
	defer a.Shutdown(context.Background())
	cfg.Addr = a.Addr().String()
	b, _ := New(cfg, Env{Dev: true}, http.HandlerFunc(ok), discard)
	if err := b.Listen(); err == nil || !strings.Contains(err.Error(), "app listen on") {
		t.Fatalf("second Listen err = %v", err)
	}
}

func TestUnixSocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s.sock")
	cfg := defaults()
	cfg.Addr = "unix:" + sock
	s, err := New(cfg, Env{Dev: true}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "unix")
	}), discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	go s.Serve()
	defer s.Shutdown(context.Background())
	client := &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
	}}
	resp, err := client.Get("http://unix/")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "unix" {
		t.Fatalf("body = %q", b)
	}
}

func TestManagement(t *testing.T) {
	if _, err := NewManagement(ManagementConfig{}, http.HandlerFunc(ok), discard); err == nil {
		t.Fatal("empty management addr accepted")
	}
	s, err := NewManagement(ManagementConfig{Addr: "127.0.0.1:0"}, http.HandlerFunc(ok), discard)
	if err != nil || s.TLS() {
		t.Fatalf("NewManagement: %v, tls %v", err, s.TLS())
	}
}

// writeCertAt writes a fresh self-signed certificate with name as common
// name over certFile and keyFile.
func writeCertAt(t *testing.T, certFile, keyFile, name string) *x509.CertPool {
	t.Helper()
	c, k, pool := writeCertNamed(t, name)
	for from, to := range map[string]string{c: certFile, k: keyFile} {
		b, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(to, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return pool
}

func TestCertificateReload(t *testing.T) {
	certFile, keyFile, _ := writeCert(t)
	cfg := defaults()
	cfg.Addr = "127.0.0.1:0"
	cfg.TLS = TLSConfig{Mode: TLSFiles, CertFile: certFile, KeyFile: keyFile, ReloadInterval: time.Millisecond}
	s, err := New(cfg, Env{}, http.HandlerFunc(ok), discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	go s.Serve()
	defer s.Shutdown(context.Background())

	served := func() string {
		conn, err := tls.Dial("tcp", s.Addr().String(), &tls.Config{InsecureSkipVerify: true})
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		return conn.ConnectionState().PeerCertificates[0].Subject.CommonName
	}
	if got := served(); got != "tenon test" {
		t.Fatalf("first certificate %q", got)
	}
	// A broken file keeps the current certificate.
	if err := os.WriteFile(keyFile, []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond)
	if got := served(); got != "tenon test" {
		t.Fatalf("after a broken key: %q", got)
	}
	writeCertAt(t, certFile, keyFile, "renewed")
	time.Sleep(5 * time.Millisecond)
	if got := served(); got != "renewed" {
		t.Fatalf("after renewal: %q", got)
	}
}

func TestProxyProtocolServer(t *testing.T) {
	cfg := defaults()
	cfg.Addr = "127.0.0.1:0"
	cfg.TLS.Mode = TLSOff
	cfg.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")}
	cfg.ProxyProtocol = true
	s, err := New(cfg, Env{Dev: true}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.RemoteAddr)
	}), discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	go s.Serve()
	defer s.Shutdown(context.Background())
	conn, err := net.Dial("tcp", s.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	io.WriteString(conn, "PROXY TCP4 198.51.100.7 10.0.0.1 4242 80\r\nGET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	resp, _ := io.ReadAll(conn)
	if !strings.HasSuffix(string(resp), "198.51.100.7:4242") {
		t.Fatalf("response %q", resp)
	}
}

func acmeConfig(t *testing.T) Config {
	c := defaults()
	c.Domains = []string{"app.example"}
	c.TLS.ACME = ACMEConfig{AgreeTOS: true, Directory: "letsencrypt-staging", Challenge: "tls-alpn-01", StoreDir: t.TempDir()}
	return c
}

func TestACMEMode(t *testing.T) {
	// Domains outside dev select acme.
	s, err := New(acmeConfig(t), Env{}, http.HandlerFunc(ok), discard)
	if err != nil {
		t.Fatal(err)
	}
	if s.acme == nil || !s.tls || s.addr != ":8443" || s.plain != nil {
		t.Fatalf("server = %+v", s)
	}
	if !strings.Contains(strings.Join(s.srv.TLSConfig.NextProtos, ","), "acme-tls/1") {
		t.Fatal("TLS-ALPN-01 not offered")
	}
	if s.CheckHealth(context.Background()) != nil {
		t.Fatal("no first certificate must not fail readiness")
	}
	// Under dev, domains alone keep plain HTTP on loopback.
	if s, err := New(acmeConfig(t), Env{Dev: true}, http.HandlerFunc(ok), discard); err != nil || s.acme != nil {
		t.Fatalf("dev = %+v %v", s, err)
	}

	for name, change := range map[string]func(*Config){
		"no domains":       func(c *Config) { c.Domains = nil; c.TLS.Mode = TLSACME },
		"terms not agreed": func(c *Config) { c.TLS.ACME.AgreeTOS = false },
		"http-01 no port":  func(c *Config) { c.TLS.ACME.Challenge = "http-01" },
		"bad challenge":    func(c *Config) { c.TLS.ACME.Challenge = "dns-01" },
		"plain directory":  func(c *Config) { c.TLS.ACME.Directory = "http://ca.example/dir" },
		"missing CA file":  func(c *Config) { c.TLS.ACME.CAFile = filepath.Join(t.TempDir(), "none.pem") },
		"redirect, no TLS": func(c *Config) {
			c.TLS.Mode = TLSOff
			c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
			c.HTTPAddr = ":0"
		},
	} {
		c := acmeConfig(t)
		change(&c)
		if _, err := New(c, Env{}, http.HandlerFunc(ok), discard); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestHTTPRedirect(t *testing.T) {
	c := acmeConfig(t)
	c.Addr, c.HTTPAddr = "127.0.0.1:0", "127.0.0.1:0"
	c.TLS.ACME.Challenge = "http-01"
	s, err := New(c, Env{}, http.HandlerFunc(ok), discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	go s.plain.Serve()
	t.Cleanup(func() { s.Shutdown(context.Background()) })
	base := "http://" + s.plain.Addr().String()
	for _, tc := range []struct {
		method, host, path string
		code               int
		location           string
	}{
		{"GET", "app.example", "/a?b=1", 301, "https://app.example/a?b=1"},
		{"GET", "APP.example:80", "/", 301, "https://app.example/"},
		{"GET", "evil.example", "/", 421, ""},
		{"POST", "app.example", "/", 400, ""},
		{"GET", "app.example", "/.well-known/acme-challenge/unknown", 404, ""},
	} {
		req, _ := http.NewRequest(tc.method, base+tc.path, nil)
		req.Host = tc.host
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != tc.code || resp.Header.Get("Location") != tc.location {
			t.Errorf("%s %s%s = %d %q", tc.method, tc.host, tc.path, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
}

func TestLocalMode(t *testing.T) {
	c := defaults()
	c.Addr = "127.0.0.1:0"
	c.TLS.Mode, c.TLS.LocalCADir = TLSLocal, t.TempDir()
	if _, err := New(c, Env{}, http.HandlerFunc(ok), discard); err == nil || !strings.Contains(err.Error(), "tenon cert install") {
		t.Fatalf("no CA = %v", err)
	}
	ca, err := localca.Create(c.TLS.LocalCADir, nil)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(c, Env{}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "local") }), discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	go s.Serve()
	t.Cleanup(func() { s.Shutdown(context.Background()) })
	roots := x509.NewCertPool()
	roots.AddCert(ca.Cert)
	_, port, _ := net.SplitHostPort(s.Addr().String())
	for _, host := range []string{"localhost", "app.localhost", "127.0.0.1"} {
		tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", s.Addr().String())
		}}
		resp, err := (&http.Client{Transport: tr}).Get("https://" + net.JoinHostPort(host, port) + "/")
		if err != nil {
			t.Fatalf("%s: %v", host, err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		tr.CloseIdleConnections()
		if string(b) != "local" {
			t.Fatalf("%s: %q", host, b)
		}
	}
}

func TestOnShutdown(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	cfg := defaults()
	cfg.Addr = "127.0.0.1:0"
	s, err := New(cfg, Env{Dev: true}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release // a stream, until shutdown begins
	}), discard)
	if err != nil {
		t.Fatal(err)
	}
	s.OnShutdown(func() { close(release) })
	if err := s.Listen(); err != nil {
		t.Fatal(err)
	}
	go s.Serve()
	go http.Get("http://" + s.Addr().String() + "/")
	<-started
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	if err := s.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("Shutdown took %v: the hook did not end the request", d)
	}
}
