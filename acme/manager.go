package acme

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	mrand "math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Challenge types.
const (
	TLSALPN01 = "tls-alpn-01"
	HTTP01    = "http-01"
)

// ALPNProto is the ALPN protocol of TLS-ALPN-01 (RFC 8737); the server's
// tls.Config must offer it. [Manager.TLSConfig] does.
const ALPNProto = "acme-tls/1"

// ManagerOptions configures [NewManager].
type ManagerOptions struct {
	// Domains are the DNS names of the certificate.
	Domains []string
	// Email is the account contact, for the CA's expiry and policy mail.
	Email string
	// AgreeTOS accepts the CA's terms of service; it must be true.
	AgreeTOS bool
	// DirectoryURL is the CA; the default is Let's Encrypt.
	DirectoryURL string
	// Challenge is TLSALPN01 (the default: only port 443 is needed) or
	// HTTP01 (port 80 must reach [Manager.HTTPHandler]).
	Challenge string
	// Profile is the CA's certificate profile; empty means its default.
	Profile string
	// Store keeps the account and the certificate.
	Store Store
	// HTTPClient talks to the CA; nil means a client with a timeout.
	HTTPClient *http.Client
	Log        *slog.Logger
}

// Manager obtains a certificate for its domains and keeps it renewed.
type Manager struct {
	o      ManagerOptions
	client *Client
	prefix string // store prefix for this CA
	now    func() time.Time

	cert atomic.Pointer[tls.Certificate]

	mu     sync.Mutex                  // guards alpn and tokens, read during handshakes
	alpn   map[string]*tls.Certificate // TLS-ALPN-01 certificates by name
	tokens map[string]string           // HTTP-01 key authorizations by token

	clientMu sync.Mutex // guards client and ready, held during registration
	ready    bool       // account registered

	cancel context.CancelFunc
	done   chan struct{}
}

// NewManager checks o and returns a Manager. Call Start to load or obtain
// the certificate.
func NewManager(o ManagerOptions) (*Manager, error) {
	if len(o.Domains) == 0 {
		return nil, errors.New("acme: no domains")
	}
	for i, d := range o.Domains {
		d = strings.ToLower(strings.TrimSuffix(d, "."))
		if d == "" || strings.ContainsAny(d, "/:* ") || strings.HasPrefix(d, ".") || strings.Contains(d, "..") {
			return nil, fmt.Errorf("acme: %q is not a domain name (wildcards need DNS-01, not supported yet)", o.Domains[i])
		}
		o.Domains[i] = d
	}
	if !o.AgreeTOS {
		return nil, errors.New("acme: the CA's terms of service must be accepted (agree-tos)")
	}
	if o.Store == nil {
		return nil, errors.New("acme: no store")
	}
	if o.DirectoryURL == "" {
		o.DirectoryURL = LetsEncrypt
	}
	u, err := url.Parse(o.DirectoryURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("acme: directory %q is not an https URL", o.DirectoryURL)
	}
	switch o.Challenge {
	case "":
		o.Challenge = TLSALPN01
	case TLSALPN01, HTTP01:
	default:
		return nil, fmt.Errorf("acme: unknown challenge %q: use %s or %s", o.Challenge, TLSALPN01, HTTP01)
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Manager{
		o: o, now: time.Now, alpn: map[string]*tls.Certificate{}, tokens: map[string]string{},
		prefix: storeDir(u),
	}, nil
}

// storeDir names a CA in the store: its host and path.
func storeDir(u *url.URL) string {
	s := strings.ToLower(u.Host + u.Path)
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-' {
			return r
		}
		return '_'
	}, s)
}

func (m *Manager) certName() string { return m.prefix + "/" + m.o.Domains[0] + ".pem" }

// TLSConfig returns a server configuration that serves the certificate
// and answers TLS-ALPN-01 challenges.
func (m *Manager) TLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: m.GetCertificate,
		NextProtos:     []string{"h2", "http/1.1", ALPNProto},
	}
}

// GetCertificate is for tls.Config.GetCertificate.
func (m *Manager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if slices.Contains(hello.SupportedProtos, ALPNProto) {
		m.mu.Lock()
		c := m.alpn[strings.ToLower(hello.ServerName)]
		m.mu.Unlock()
		if c == nil {
			return nil, fmt.Errorf("acme: no challenge pending for %q", hello.ServerName)
		}
		return c, nil
	}
	if c := m.cert.Load(); c != nil {
		return c, nil
	}
	return nil, errors.New("acme: no certificate yet")
}

// HTTPHandler answers HTTP-01 challenges and passes other requests to
// fallback; nil means a redirect to https.
func (m *Manager) HTTPHandler(fallback http.Handler) http.Handler {
	if fallback == nil {
		fallback = http.HandlerFunc(redirectHTTPS)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.URL.Path, "/.well-known/acme-challenge/")
		if !ok {
			fallback.ServeHTTP(w, r)
			return
		}
		m.mu.Lock()
		ka, found := m.tokens[token]
		m.mu.Unlock()
		if !found || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(ka))
	})
}

func redirectHTTPS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "use https", http.StatusBadRequest)
		return
	}
	host := r.Host
	if h, _, ok := strings.Cut(host, ":"); ok && !strings.HasPrefix(host, "[") {
		host = h
	}
	http.Redirect(w, r, "https://"+host+r.URL.RequestURI(), http.StatusMovedPermanently)
}

// Start loads the stored certificate and starts renewing in the
// background. The first certificate is obtained once the server listens,
// so a missing one does not fail startup.
func (m *Manager) Start(ctx context.Context) error {
	if err := m.load(ctx); err != nil {
		m.o.Log.Warn("acme: stored certificate not usable", "error", err.Error())
	}
	run, cancel := context.WithCancel(context.WithoutCancel(ctx))
	m.cancel, m.done = cancel, make(chan struct{})
	go func() {
		defer close(m.done)
		m.loop(run)
	}()
	return nil
}

// Stop ends the renewal loop.
func (m *Manager) Stop(ctx context.Context) error {
	if m.cancel == nil {
		return nil
	}
	m.cancel()
	select {
	case <-m.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CheckHealth fails when the certificate has expired or is about to,
// which means renewals have failed for a long time. A missing first
// certificate does not fail it: readiness must not keep the CA away.
func (m *Manager) CheckHealth(context.Context) error {
	c := m.cert.Load()
	if c == nil {
		return nil
	}
	life := c.Leaf.NotAfter.Sub(c.Leaf.NotBefore)
	if left := c.Leaf.NotAfter.Sub(m.now()); left < life/10 {
		return fmt.Errorf("acme: certificate for %s expires in %s and was not renewed", m.o.Domains[0], left.Round(time.Minute))
	}
	return nil
}

// load reads the stored certificate if it covers the domains.
func (m *Manager) load(ctx context.Context) error {
	data, err := m.o.Store.Get(ctx, m.certName())
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	c, err := tls.X509KeyPair(data, data)
	if err != nil {
		return err
	}
	for _, d := range m.o.Domains {
		if c.Leaf.VerifyHostname(d) != nil {
			return fmt.Errorf("stored certificate does not cover %s", d)
		}
	}
	if !m.now().Before(c.Leaf.NotAfter) {
		return errors.New("stored certificate has expired")
	}
	m.cert.Store(&c)
	return nil
}

// loop renews when due, retrying failures with a growing delay.
func (m *Manager) loop(ctx context.Context) {
	backoff := time.Minute
	for {
		at, recheck := m.renewAt(ctx)
		wait := min(at.Sub(m.now()), recheck)
		if wait > 0 {
			t := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			if m.now().Before(at) {
				continue // a recheck of the renewal info
			}
		}
		if err := m.obtain(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			m.o.Log.Error("acme: certificate not obtained", "domains", m.o.Domains, "retry_in", backoff.String(), "error", err.Error())
			t := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-t.C:
			}
			backoff = min(backoff*2, time.Hour)
			continue
		}
		backoff = time.Minute
	}
}

// renewAt returns when to renew and when to look again at the CA's
// advice.
func (m *Manager) renewAt(ctx context.Context) (at time.Time, recheck time.Duration) {
	c := m.cert.Load()
	if c == nil {
		return m.now(), 0
	}
	leaf := c.Leaf
	at = leaf.NotAfter.Add(-leaf.NotAfter.Sub(leaf.NotBefore) / 3)
	recheck = 24 * time.Hour
	if m.ensureClient(ctx) == nil {
		if ri, err := m.client.RenewalInfo(ctx, leaf); err != nil {
			m.o.Log.Warn("acme: renewal info", "error", err.Error())
		} else if ri != nil {
			w := ri.SuggestedWindow
			at = w.Start.Add(time.Duration(mrand.Int64N(int64(w.End.Sub(w.Start)))))
			recheck = min(max(ri.RetryAfter, time.Minute), 24*time.Hour)
		}
	}
	return at, recheck
}

// ensureClient loads or creates the account key and registers.
func (m *Manager) ensureClient(ctx context.Context) error {
	m.clientMu.Lock()
	defer m.clientMu.Unlock()
	if m.ready {
		return nil
	}
	if m.client == nil {
		name := m.prefix + "/account.pem"
		var key *ecdsa.PrivateKey
		data, err := m.o.Store.Get(ctx, name)
		switch {
		case err == nil:
			key, err = parseKey(data)
			if err != nil {
				return fmt.Errorf("acme: account key %s: %w", name, err)
			}
		case isNotFound(err):
			key, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
			pemKey, err := marshalKey(key)
			if err != nil {
				return err
			}
			if err := m.o.Store.Put(ctx, name, pemKey); err != nil {
				return fmt.Errorf("acme: save account key: %w", err)
			}
		default:
			return fmt.Errorf("acme: account key: %w", err)
		}
		m.client = &Client{DirectoryURL: m.o.DirectoryURL, Key: key, HTTPClient: m.o.HTTPClient}
	}
	var contact []string
	if m.o.Email != "" {
		contact = []string{"mailto:" + m.o.Email}
	}
	if err := m.client.Register(ctx, contact, m.o.AgreeTOS); err != nil {
		return err
	}
	m.ready = true
	return nil
}

// obtain runs an order to its certificate.
func (m *Manager) obtain(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if err := m.ensureClient(ctx); err != nil {
		return err
	}
	replaces := ""
	if c := m.cert.Load(); c != nil {
		replaces, _ = CertID(c.Leaf)
	}
	order, err := m.client.NewOrder(ctx, m.o.Domains, m.o.Profile, replaces)
	if err != nil {
		return err
	}
	thumb, err := Thumbprint(&m.client.Key.PublicKey)
	if err != nil {
		return err
	}
	for _, au := range order.Authorizations {
		if err := m.authorize(ctx, au, thumb); err != nil {
			return err
		}
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	csr, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: m.o.Domains[0]}, DNSNames: m.o.Domains,
	}, key)
	if err != nil {
		return err
	}
	chain, err := m.client.Finalize(ctx, order, csr)
	if err != nil {
		return err
	}
	keyPEM, err := marshalKey(key)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	for _, der := range chain {
		_ = pem.Encode(&buf, &pem.Block{Type: "CERTIFICATE", Bytes: der})
	}
	buf.Write(keyPEM)
	c, err := tls.X509KeyPair(buf.Bytes(), buf.Bytes())
	if err != nil {
		return fmt.Errorf("acme: issued certificate: %w", err)
	}
	for _, d := range m.o.Domains {
		if err := c.Leaf.VerifyHostname(d); err != nil {
			return fmt.Errorf("acme: issued certificate: %w", err)
		}
	}
	if err := m.o.Store.Put(ctx, m.certName(), buf.Bytes()); err != nil {
		m.o.Log.Error("acme: certificate obtained but not stored", "error", err.Error())
	}
	m.cert.Store(&c)
	m.o.Log.Info("acme: certificate obtained", "domains", m.o.Domains, "not_after", c.Leaf.NotAfter)
	return nil
}

// authorize solves one authorization with the configured challenge.
func (m *Manager) authorize(ctx context.Context, url, thumb string) error {
	a, err := m.client.Authorization(ctx, url)
	if err != nil {
		return err
	}
	if a.Status == "valid" {
		return nil
	}
	i := slices.IndexFunc(a.Challenges, func(c Challenge) bool { return c.Type == m.o.Challenge })
	if i < 0 {
		return fmt.Errorf("acme: the CA offers no %s challenge for %s", m.o.Challenge, a.Identifier.Value)
	}
	ch := a.Challenges[i]
	ka := ch.Token + "." + thumb
	name := a.Identifier.Value
	m.mu.Lock()
	switch ch.Type {
	case TLSALPN01:
		c, err := alpnCert(name, ka)
		if err != nil {
			m.mu.Unlock()
			return err
		}
		m.alpn[name] = c
	case HTTP01:
		m.tokens[ch.Token] = ka
	}
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.alpn, name)
		delete(m.tokens, ch.Token)
		m.mu.Unlock()
	}()
	if err := m.client.Accept(ctx, ch); err != nil {
		return err
	}
	return m.client.WaitAuthorization(ctx, url)
}

// idPeACMEIdentifier is the TLS-ALPN-01 extension (RFC 8737).
var idPeACMEIdentifier = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 1, 31}

// alpnCert returns the self-signed certificate that answers a
// TLS-ALPN-01 challenge for name.
func alpnCert(name, keyAuth string) (*tls.Certificate, error) {
	sum := sha256.Sum256([]byte(keyAuth))
	ext, err := asn1.Marshal(sum[:])
	if err != nil {
		return nil, err
	}
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber:    big.NewInt(1),
		Subject:         pkix.Name{CommonName: "ACME challenge"},
		NotBefore:       time.Now().Add(-time.Hour),
		NotAfter:        time.Now().Add(24 * time.Hour),
		DNSNames:        []string{name},
		ExtraExtensions: []pkix.Extension{{Id: idPeACMEIdentifier, Critical: true, Value: ext}},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

func marshalKey(k *ecdsa.PrivateKey) ([]byte, error) {
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
}

func parseKey(data []byte) (*ecdsa.PrivateKey, error) {
	b, _ := pem.Decode(data)
	if b == nil {
		return nil, errors.New("no PEM block")
	}
	k, err := x509.ParsePKCS8PrivateKey(b.Bytes)
	if err != nil {
		return nil, err
	}
	ek, ok := k.(*ecdsa.PrivateKey)
	if !ok || ek.Curve != elliptic.P256() {
		return nil, errors.New("not an ECDSA P-256 key")
	}
	return ek, nil
}
