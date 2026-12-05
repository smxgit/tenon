package acme

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// served is the server under test: a TLS listener with the manager's
// configuration, or an HTTP one with its handler.
func serveTLS(t *testing.T, m *Manager) string {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", m.TLSConfig())
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") })}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().String()
}

func newTestManager(t *testing.T, ca *fakeCA, store Store, challenge string) *Manager {
	t.Helper()
	m, err := NewManager(ManagerOptions{
		Domains: []string{"app.example", "www.app.example"}, Email: "ops@app.example", AgreeTOS: true,
		DirectoryURL: ca.url("/dir"), Challenge: challenge, Store: store, HTTPClient: ca.srv.Client(),
		Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func newStore(t *testing.T) *DirStore {
	s, err := NewDirStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// fetch gets https://name/ from addr, trusting the fake CA.
func fetch(t *testing.T, ca *fakeCA, addr, name string) (string, *x509.Certificate) {
	t.Helper()
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{RootCAs: ca.roots(), ServerName: name},
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
		},
	}
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr}).Get("https://" + name + "/")
	if err != nil {
		t.Fatalf("https://%s: %v", name, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b), resp.TLS.PeerCertificates[0]
}

func TestObtainTLSALPN(t *testing.T) {
	ca := newFakeCA(t)
	store := newStore(t)
	m := newTestManager(t, ca, store, "")
	addr := serveTLS(t, m)
	ca.target = addr

	if _, err := m.GetCertificate(&tls.ClientHelloInfo{ServerName: "app.example"}); err == nil {
		t.Fatal("certificate before obtaining one")
	}
	if err := m.obtain(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app.example", "www.app.example"} {
		if body, _ := fetch(t, ca, addr, name); body != "hello" {
			t.Fatalf("%s: %q", name, body)
		}
	}

	// Another instance (or a restart) loads it from the store.
	m2 := newTestManager(t, ca, store, "")
	if err := m2.load(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	c, err := m2.GetCertificate(&tls.ClientHelloInfo{ServerName: "app.example"})
	if err != nil || !c.Leaf.Equal(ca.issued[0]) {
		t.Fatalf("reloaded = %v %v", c, err)
	}
	// The account is reused.
	ca.target = serveTLS(t, m2)
	if err := m2.obtain(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	if len(ca.accounts) != 1 {
		t.Fatalf("%d accounts", len(ca.accounts))
	}
}

func TestObtainHTTP01(t *testing.T) {
	ca := newFakeCA(t)
	m := newTestManager(t, ca, newStore(t), HTTP01)
	srv := httptest.NewServer(m.HTTPHandler(nil))
	t.Cleanup(srv.Close)
	ca.target = strings.TrimPrefix(srv.URL, "http://")
	if err := m.obtain(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	if m.cert.Load() == nil {
		t.Fatal("no certificate")
	}
	// Other requests go to https; finished challenges are gone.
	req, _ := http.NewRequest("GET", srv.URL+"/notes?x=1", nil)
	req.Host = "app.example:80"
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 301 || resp.Header.Get("Location") != "https://app.example/notes?x=1" {
		t.Fatalf("redirect = %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	if len(m.tokens) != 0 {
		t.Fatal("challenge tokens left")
	}
}

func TestChallengeFailure(t *testing.T) {
	ca := newFakeCA(t)
	m := newTestManager(t, ca, newStore(t), "")
	ca.target = "127.0.0.1:1" // nothing listens
	err := m.obtain(testCtx(t))
	if e, ok := errors.AsType[*Error](err); !ok || !strings.Contains(e.Type, "unauthorized") {
		t.Fatalf("err = %v", err)
	}
}

func TestBadNonceRetried(t *testing.T) {
	ca := newFakeCA(t)
	m := newTestManager(t, ca, newStore(t), "")
	ca.target = serveTLS(t, m)
	ca.badNonce = 2
	if err := m.obtain(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	ca.badNonce = 10
	if err := m.obtain(testCtx(t)); err == nil {
		t.Fatal("endless badNonce accepted")
	}
}

func TestRenewal(t *testing.T) {
	ca := newFakeCA(t)
	ca.lifetime = 9 * 24 * time.Hour
	m := newTestManager(t, ca, newStore(t), "")
	ca.target = serveTLS(t, m)
	ctx := testCtx(t)
	if err := m.obtain(ctx); err != nil {
		t.Fatal(err)
	}
	leaf := m.cert.Load().Leaf

	// Without ARI: when a third of the lifetime is left.
	at, recheck := m.renewAt(ctx)
	if want := leaf.NotAfter.Add(-leaf.NotAfter.Sub(leaf.NotBefore) / 3); !at.Equal(want) || recheck != 24*time.Hour {
		t.Fatalf("renew at %v (recheck %v), want %v", at, recheck, want)
	}

	// With ARI: inside the CA's window, and the new order names the old
	// certificate.
	ca.ari = true
	m.client.dir = nil
	start := time.Now().Add(time.Hour)
	ca.window = func(*x509.Certificate) (time.Time, time.Time) { return start, start.Add(2 * time.Hour) }
	at, recheck = m.renewAt(ctx)
	if at.Before(start) || at.After(start.Add(2*time.Hour)) || recheck != 6*time.Hour {
		t.Fatalf("renew at %v (recheck %v), window from %v", at, recheck, start)
	}
	if err := m.obtain(ctx); err != nil {
		t.Fatal(err)
	}
	id, _ := CertID(leaf)
	if len(ca.replaces) != 1 || ca.replaces[0] != id {
		t.Fatalf("replaces = %v, want %s", ca.replaces, id)
	}
	if m.cert.Load().Leaf.Equal(leaf) {
		t.Fatal("certificate not replaced")
	}
}

func TestLoopObtains(t *testing.T) {
	ca := newFakeCA(t)
	m := newTestManager(t, ca, newStore(t), "")
	addr := serveTLS(t, m)
	ca.target = addr
	if err := m.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Stop(context.Background()) })
	deadline := time.Now().Add(10 * time.Second)
	for m.cert.Load() == nil {
		if time.Now().After(deadline) {
			t.Fatal("no certificate obtained")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if body, _ := fetch(t, ca, addr, "app.example"); body != "hello" {
		t.Fatal(body)
	}
	if err := m.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCheckHealth(t *testing.T) {
	ca := newFakeCA(t)
	ca.lifetime = 10 * 24 * time.Hour
	m := newTestManager(t, ca, newStore(t), "")
	ca.target = serveTLS(t, m)
	if m.CheckHealth(context.Background()) != nil {
		t.Fatal("no certificate yet must not fail readiness")
	}
	if err := m.obtain(testCtx(t)); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckHealth(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.now = func() time.Time { return time.Now().Add(9*24*time.Hour + 12*time.Hour) }
	if m.CheckHealth(context.Background()) == nil {
		t.Fatal("certificate about to expire reported healthy")
	}
}

func TestNewManagerChecks(t *testing.T) {
	store := newStore(t)
	ok := ManagerOptions{Domains: []string{"a.example"}, AgreeTOS: true, Store: store}
	for name, change := range map[string]func(*ManagerOptions){
		"no domains":    func(o *ManagerOptions) { o.Domains = nil },
		"wildcard":      func(o *ManagerOptions) { o.Domains = []string{"*.a.example"} },
		"port":          func(o *ManagerOptions) { o.Domains = []string{"a.example:443"} },
		"no tos":        func(o *ManagerOptions) { o.AgreeTOS = false },
		"no store":      func(o *ManagerOptions) { o.Store = nil },
		"http dir":      func(o *ManagerOptions) { o.DirectoryURL = "http://ca.example/dir" },
		"bad challenge": func(o *ManagerOptions) { o.Challenge = "dns-01" },
	} {
		o := ok
		o.Domains = []string{"a.example"}
		change(&o)
		if _, err := NewManager(o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	m, err := NewManager(ManagerOptions{Domains: []string{"A.Example."}, AgreeTOS: true, Store: store})
	if err != nil || m.o.Domains[0] != "a.example" || m.o.DirectoryURL != LetsEncrypt || m.o.Challenge != TLSALPN01 {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestDirStore(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	if _, err := s.Get(ctx, "a/b.pem"); !isNotFound(err) {
		t.Fatalf("missing = %v", err)
	}
	if err := s.Put(ctx, "a/b.pem", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Get(ctx, "a/b.pem"); err != nil || string(b) != "x" {
		t.Fatalf("%q %v", b, err)
	}
	for _, bad := range []string{"../x", "/etc/passwd", "a/../../x", "", `a\b`} {
		if s.Put(ctx, bad, nil) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestThumbprint(t *testing.T) {
	// RFC 7638 3.1 uses an RSA key; this checks the EC member order instead.
	k, _ := parseKey([]byte(testKey))
	j, _ := jwk(&k.PublicKey)
	if !strings.HasPrefix(string(j), `{"crv":"P-256","kty":"EC","x":"`) {
		t.Fatal(string(j))
	}
	if tp, err := Thumbprint(&k.PublicKey); err != nil || len(tp) != 43 {
		t.Fatal(tp, err)
	}
}

const testKey = `-----BEGIN PRIVATE KEY-----
MIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQgevZzL1gdAFr88hb2
OF/2NxApJCzGCEDdfSp6VQO30hyhRANCAAQRWz+jn65BtOMvdyHKcvjBeBSDZH2r
1RTwjmYSi9R/zpBnuQ4EiMnCqfMPWiZqB4QdbAd0E7oH50VpuZ1P087G
-----END PRIVATE KEY-----
`
