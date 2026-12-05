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
		{"files missing", func(c *Config) { c.TLS = TLSConfig{TLSFiles, "/nope.pem", "/nope.key"} }, Env{}, "", "load TLS certificate"},
		{"acme not yet", func(c *Config) { c.TLS.Mode = "acme" }, Env{}, "", `unknown server.tls.mode "acme"`},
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
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "tenon test"},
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
