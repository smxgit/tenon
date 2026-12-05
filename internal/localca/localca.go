// Package localca is the local certificate authority of the "local" TLS
// mode: "tenon cert install" creates it and adds it to the system's trust
// store, and the server issues certificates from it on the fly.
//
// The CA carries name constraints: it can only sign for localhost, the
// reserved private names (.test, .internal, .lan, home.arpa, .localhost),
// private and loopback addresses, and the domains given at creation. If
// its key leaked, it could not be used to impersonate a public site.
package localca

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/netip"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// File names in the CA directory.
const (
	CertFile = "rootCA.pem"
	KeyFile  = "rootCA-key.pem"
)

// PrivateNames are the DNS names every local CA may sign for.
var PrivateNames = []string{"localhost", "test", "internal", "lan", "home.arpa"}

// PrivateRanges are the addresses every local CA may sign for.
var PrivateRanges = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("::1/128"), netip.MustParsePrefix("fc00::/7"),
}

// CA is a loaded local CA.
type CA struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
	Dir  string
}

// DefaultDir is where the CA lives: the user's configuration directory.
func DefaultDir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("localca: %w", err)
	}
	return filepath.Join(d, "tenon", "local-ca"), nil
}

// Create makes a new CA in dir, allowed to sign for the private names and
// for extra domains. It refuses to replace an existing one.
func Create(dir string, extra []string) (*CA, error) {
	if _, err := os.Stat(filepath.Join(dir, KeyFile)); err == nil {
		return nil, fmt.Errorf("localca: a CA already exists in %s", dir)
	}
	permitted := slices.Clone(PrivateNames)
	for _, d := range extra {
		d = strings.ToLower(strings.Trim(d, "."))
		if d == "" || strings.ContainsAny(d, "/:* ") || !strings.Contains(d, ".") {
			return nil, fmt.Errorf("localca: %q is not a domain name", d)
		}
		permitted = append(permitted, d)
	}
	var ranges []*net.IPNet
	for _, p := range PrivateRanges {
		ranges = append(ranges, &net.IPNet{IP: p.Addr().AsSlice(), Mask: net.CIDRMask(p.Bits(), p.Addr().BitLen())})
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject: pkix.Name{
			Organization: []string{"Tenon local CA"},
			CommonName:   "Tenon local CA " + owner() + " " + hex.EncodeToString(serial.Bytes()[:4]),
		},
		NotBefore:                   time.Now().Add(-time.Hour),
		NotAfter:                    time.Now().AddDate(10, 0, 0),
		IsCA:                        true,
		BasicConstraintsValid:       true,
		MaxPathLenZero:              true,
		KeyUsage:                    x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		PermittedDNSDomainsCritical: true,
		PermittedDNSDomains:         permitted,
		PermittedIPRanges:           ranges,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("localca: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, KeyFile), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		return nil, fmt.Errorf("localca: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, CertFile), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		return nil, fmt.Errorf("localca: %w", err)
	}
	return Load(dir)
}

// owner names the user and host, so that several CAs can be told apart.
func owner() string {
	name := "user"
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	if h, err := os.Hostname(); err == nil {
		name += "@" + h
	}
	return name
}

// ErrNoCA is returned by Load when the directory holds no CA.
var ErrNoCA = errors.New("localca: no local CA: run \"tenon cert install\" first")

// Load reads the CA of dir.
func Load(dir string) (*CA, error) {
	certPEM, err := os.ReadFile(filepath.Join(dir, CertFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w (looked in %s)", ErrNoCA, dir)
	}
	if err != nil {
		return nil, err
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, KeyFile))
	if err != nil {
		return nil, fmt.Errorf("localca: %w", err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, fmt.Errorf("localca: %w", err)
	}
	key, ok := pair.PrivateKey.(*ecdsa.PrivateKey)
	if !ok || !pair.Leaf.IsCA {
		return nil, errors.New("localca: not an ECDSA CA")
	}
	return &CA{Cert: pair.Leaf, Key: key, Dir: dir}, nil
}

// CertPath is the CA certificate file, to install in trust stores.
func (ca *CA) CertPath() string { return filepath.Join(ca.Dir, CertFile) }

// SHA1 is the certificate fingerprint some trust store tools need.
func (ca *CA) SHA1() string {
	sum := sha1.Sum(ca.Cert.Raw)
	return strings.ToUpper(hex.EncodeToString(sum[:]))
}

// Allowed reports whether the CA may sign for name (a DNS name or an IP).
func (ca *CA) Allowed(name string) bool {
	if ip, err := netip.ParseAddr(name); err == nil {
		ip = ip.Unmap()
		for _, r := range ca.Cert.PermittedIPRanges {
			if r.Contains(ip.AsSlice()) {
				return true
			}
		}
		return false
	}
	name = strings.ToLower(name)
	for _, d := range ca.Cert.PermittedDNSDomains {
		if name == d || strings.HasSuffix(name, "."+d) {
			return true
		}
	}
	return false
}

// Issuer returns a tls.Config.GetCertificate that issues, and caches for
// their lifetime, certificates for the names the CA may sign for and that
// allow accepts. A connection without server name gets a certificate for
// the address it reached.
func (ca *CA) Issuer(allow func(name string) bool) func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	var mu sync.Mutex
	cache := map[string]*tls.Certificate{}
	return func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		name := strings.ToLower(strings.TrimSuffix(hello.ServerName, "."))
		if name == "" && hello.Conn != nil {
			if ap, err := netip.ParseAddrPort(hello.Conn.LocalAddr().String()); err == nil {
				name = ap.Addr().Unmap().String()
			}
		}
		if name == "" || !ca.Allowed(name) || !allow(name) {
			return nil, fmt.Errorf("localca: no certificate for %q", name)
		}
		mu.Lock()
		defer mu.Unlock()
		if c := cache[name]; c != nil && time.Until(c.Leaf.NotAfter) > time.Hour {
			return c, nil
		}
		c, err := ca.issue(name)
		if err != nil {
			return nil, err
		}
		cache[name] = c
		return c, nil
	}
}

// issue signs a 7-day certificate for name.
func (ca *CA) issue(name string) (*tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 127))
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{Organization: []string{"Tenon local"}},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(7 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip, err := netip.ParseAddr(name); err == nil {
		tmpl.IPAddresses = []net.IP{ip.AsSlice()}
	} else {
		tmpl.DNSNames = []string{name}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, ca.Cert, &key.PublicKey, ca.Key)
	if err != nil {
		return nil, err
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, err
	}
	return &tls.Certificate{Certificate: [][]byte{der, ca.Cert.Raw}, PrivateKey: key, Leaf: leaf}, nil
}
