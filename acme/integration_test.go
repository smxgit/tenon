package acme_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/acme"
)

// TestRealCA obtains a certificate from a real ACME server, and with
// TENON_ACME_RENEW=1 waits for the Manager to renew it on its own. It is
// skipped unless TENON_ACME_DIRECTORY is set.
//
// Against Pebble, from a clone of github.com/letsencrypt/pebble:
//
//	go run ./cmd/pebble-challtestsrv -defaultIPv4 127.0.0.1 -defaultIPv6 "" \
//	    -http01 "" -https01 "" -tlsalpn01 "" -management 127.0.0.1:8055 -dnsserver 127.0.0.1:8053
//	go run ./cmd/pebble -config $TENON/acme/testdata/pebble-config.json -dnsserver 127.0.0.1:8053
//
// then, in Tenon:
//
//	TENON_ACME_DIRECTORY=https://localhost:14000/dir \
//	TENON_ACME_CA_FILE=$PEBBLE/test/certs/pebble.minica.pem \
//	TENON_ACME_ROOTS=https://localhost:15000/roots/0 \
//	TENON_ACME_PROFILE=tenon-test TENON_ACME_RENEW=1 \
//	go test -run TestRealCA -v ./acme
//
// Against Let's Encrypt staging, on a host that the domain points to and
// that receives port 443 (or 80 with TENON_ACME_CHALLENGE=http-01):
//
//	TENON_ACME_DIRECTORY=https://acme-staging-v02.api.letsencrypt.org/directory \
//	TENON_ACME_DOMAIN=test.example.org TENON_ACME_ADDR=:443 \
//	go test -run TestRealCA -v ./acme
func TestRealCA(t *testing.T) {
	dir := os.Getenv("TENON_ACME_DIRECTORY")
	if dir == "" {
		t.Skip("TENON_ACME_DIRECTORY is not set: no ACME server to test against")
	}
	env := func(name, def string) string {
		if v := os.Getenv(name); v != "" {
			return v
		}
		return def
	}
	domain := env("TENON_ACME_DOMAIN", "tenon.test")
	challenge := env("TENON_ACME_CHALLENGE", acme.TLSALPN01)
	addr := env("TENON_ACME_ADDR", map[string]string{acme.TLSALPN01: "127.0.0.1:5001", acme.HTTP01: "127.0.0.1:5002"}[challenge])

	// The client that talks to the CA.
	caClient := &http.Client{Timeout: 30 * time.Second}
	if f := os.Getenv("TENON_ACME_CA_FILE"); f != "" {
		pemData, err := os.ReadFile(fromShell(f))
		if err != nil {
			t.Fatal(err)
		}
		pool := x509.NewCertPool()
		pool.AppendCertsFromPEM(pemData)
		caClient.Transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}
	}

	store, err := acme.NewDirStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := acme.NewManager(acme.ManagerOptions{
		Domains: []string{domain}, AgreeTOS: true, DirectoryURL: dir, Challenge: challenge,
		Profile: os.Getenv("TENON_ACME_PROFILE"), Store: store, HTTPClient: caClient,
		Log: slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatal(err)
	}

	// The server under test: TLS on addr, or HTTP-01 on addr and TLS on a
	// free port.
	hello := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") })
	tlsAddr := addr
	if challenge == acme.HTTP01 {
		plain, err := net.Listen("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		hs := &http.Server{Handler: m.HTTPHandler(nil)}
		go hs.Serve(plain)
		t.Cleanup(func() { hs.Close() })
		tlsAddr = "127.0.0.1:0"
	}
	ln, err := tls.Listen("tcp", tlsAddr, m.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: hello}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop(context.Background()) })

	leaf := func() *x509.Certificate {
		c, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: domain})
		if err != nil {
			return nil
		}
		return c.Leaf
	}
	waitFor := func(what string, d time.Duration, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(d)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("%s: not within %s", what, d)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	waitFor("first certificate", 3*time.Minute, func() bool { return leaf() != nil })
	first := leaf()
	t.Logf("certificate %x for %v, from %s to %s", first.SerialNumber, first.DNSNames, first.NotBefore, first.NotAfter)
	verify(t, ln.Addr().String(), domain)

	if os.Getenv("TENON_ACME_RENEW") == "" {
		return
	}
	life := first.NotAfter.Sub(first.NotBefore)
	waitFor("renewal", life+time.Minute, func() bool { return !leaf().Equal(first) })
	second := leaf()
	t.Logf("renewed: certificate %x, from %s to %s", second.SerialNumber, second.NotBefore, second.NotAfter)
	if !second.NotAfter.After(first.NotAfter) {
		t.Fatal("the renewed certificate does not last longer")
	}
	verify(t, ln.Addr().String(), domain)
}

// fromShell resolves a relative path from the directory the command was
// typed in (PWD), not from the package directory go test runs in.
func fromShell(p string) string {
	if wd := os.Getenv("PWD"); wd != "" && !filepath.IsAbs(p) {
		return filepath.Join(wd, p)
	}
	return p
}

// verify connects to the server as a browser would, trusting the CA's root
// (TENON_ACME_ROOTS: a URL or file with PEM roots).
func verify(t *testing.T, addr, domain string) {
	t.Helper()
	src := os.Getenv("TENON_ACME_ROOTS")
	if src == "" {
		return
	}
	var pemData []byte
	if strings.HasPrefix(src, "https://") {
		c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}} // the test CA's own management API
		resp, err := c.Get(src)
		if err != nil {
			t.Fatal(err)
		}
		pemData, _ = io.ReadAll(resp.Body)
		resp.Body.Close()
	} else {
		var err error
		if pemData, err = os.ReadFile(fromShell(src)); err != nil {
			t.Fatal(err)
		}
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pemData) {
		t.Fatalf("no roots in %s", src)
	}
	conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: domain, RootCAs: roots})
	if err != nil {
		t.Fatalf("TLS to %s as %s: %v", addr, domain, err)
	}
	conn.Close()
}
