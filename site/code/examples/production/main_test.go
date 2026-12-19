package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/site/code/sitetest"
)

var prod = []string{"TENON_PROFILE=prod"}

// secretDir holds the webhook key as a file named after its key.
func secretDir(t *testing.T) string {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "shop.webhook-key"), []byte("whk_51f3c9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Outside dev, the server refuses to start without a TLS mode.
func TestTLSRequired(t *testing.T) {
	_, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Env: prod, SecretDirs: []string{secretDir(t)},
		Keys: []string{"server.tls.mode="}})
	if err == nil || !strings.Contains(err.Error(), "server.tls.mode is required: acme (or set server.domains), files, or off behind a TLS-terminating proxy") {
		t.Errorf("no mode: %v", err)
	}
	_, err = sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Env: prod, SecretDirs: []string{secretDir(t)},
		Keys: []string{"server.tls.mode=off"}})
	if err == nil || !strings.Contains(err.Error(), "server.tls.mode off outside the dev profile needs server.trusted-proxies") {
		t.Errorf("off: %v", err)
	}
}

// files mode serves HTTPS with the certificate files.
func TestFilesMode(t *testing.T) {
	cert, key, pool := certificate(t)
	app, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Env: prod, SecretDirs: []string{secretDir(t)},
		Keys: []string{"server.tls.cert-file=" + cert, "server.tls.key-file=" + key}})
	if err != nil {
		t.Fatal(err)
	}
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	req, _ := http.NewRequest("POST", strings.Replace(app.URL, "http://", "https://", 1)+"/webhooks/payment", nil)
	req.Header.Set("X-Webhook-Key", "whk_51f3c9")
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 || resp.TLS == nil || resp.TLS.Version < tls.VersionTLS12 {
		t.Errorf("https = %d %v", resp.StatusCode, resp.TLS)
	}
}

// The secret comes from its file, works, and is never logged.
func TestSecret(t *testing.T) {
	app, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, SecretDirs: []string{secretDir(t)}})
	if err != nil {
		t.Fatal(err)
	}
	ok := sitetest.Send(t, "POST", app.URL+"/webhooks/payment", "", "", "X-Webhook-Key", "whk_51f3c9")
	bad := sitetest.Send(t, "POST", app.URL+"/webhooks/payment", "", "", "X-Webhook-Key", "guess")
	if ok.Status != 204 || bad.Status != 401 {
		t.Errorf("right key %d, wrong key %d", ok.Status, bad.Status)
	}
	logs := app.Logs.String()
	if !strings.Contains(logs, "******") || strings.Contains(logs, "whk_51f3c9") {
		t.Errorf("logs:\n%s", logs)
	}
}

// A missing secret stops the start, naming the key.
func TestSecretRequired(t *testing.T) {
	_, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets})
	if err == nil || !strings.Contains(err.Error(), "shop.webhook-key: is required") {
		t.Errorf("err = %v", err)
	}
}

// certificate writes a self-signed certificate for 127.0.0.1.
func certificate(t *testing.T) (certFile, keyFile string, pool *x509.CertPool) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "shop"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	kb, _ := x509.MarshalECPrivateKey(k)
	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	os.WriteFile(certFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kb}), 0o600)
	c, _ := x509.ParseCertificate(der)
	pool = x509.NewCertPool()
	pool.AddCert(c)
	return certFile, keyFile, pool
}
