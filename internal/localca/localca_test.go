package localca

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateLoadIssue(t *testing.T) {
	dir := t.TempDir()
	ca, err := Create(dir, []string{"corp.example"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Create(dir, nil); err == nil {
		t.Fatal("existing CA replaced")
	}
	if fi, _ := os.Stat(filepath.Join(dir, KeyFile)); fi.Mode().Perm() != 0o600 {
		t.Fatalf("key mode %v", fi.Mode())
	}
	ca2, err := Load(dir)
	if err != nil || !ca2.Cert.Equal(ca.Cert) {
		t.Fatal(err)
	}
	if _, err := Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "tenon cert install") {
		t.Fatalf("missing CA = %v", err)
	}

	roots := x509.NewCertPool()
	roots.AddCert(ca.Cert)
	get := ca.Issuer(func(name string) bool { return name != "blocked.localhost" })
	for _, name := range []string{"localhost", "app.localhost", "app.test", "x.corp.example", "127.0.0.1", "192.168.1.20", "::1"} {
		c, err := get(&tls.ClientHelloInfo{ServerName: name})
		if strings.Contains(name, ":") || strings.Count(name, ".") == 3 {
			c, err = get(&tls.ClientHelloInfo{Conn: fakeConn{name}})
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if _, err := c.Leaf.Verify(x509.VerifyOptions{DNSName: name, Roots: roots}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if again, _ := get(&tls.ClientHelloInfo{ServerName: name, Conn: fakeConn{name}}); again != c {
			t.Errorf("%s: not cached", name)
		}
	}
	for _, name := range []string{"example.com", "google.com", "localhost.evil.com", "8.8.8.8", "blocked.localhost"} {
		hello := &tls.ClientHelloInfo{ServerName: name}
		if strings.Count(name, ".") == 3 {
			hello = &tls.ClientHelloInfo{Conn: fakeConn{name}}
		}
		if _, err := get(hello); err == nil {
			t.Errorf("%s: issued", name)
		}
	}
}

// TestNameConstraints checks that the CA itself, not only Tenon, is
// limited: a certificate it signs for a public name fails verification.
func TestNameConstraints(t *testing.T) {
	ca, err := Create(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ca.issue("www.example.com")
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca.Cert)
	if _, err := c.Leaf.Verify(x509.VerifyOptions{DNSName: "www.example.com", Roots: roots}); err == nil {
		t.Fatal("the CA can sign for a public name")
	}
}

func TestTrustStoreCommands(t *testing.T) {
	ca, err := Create(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	none := func(string) bool { return false }
	fedora := func(p string) bool { return strings.HasPrefix(p, "/etc/pki/ca-trust/source/anchors") }
	for goos, want := range map[string]string{
		"darwin":  "security add-trusted-cert -r trustRoot -k ",
		"windows": "certutil -addstore -user Root " + ca.CertPath(),
	} {
		cmds, err := ca.InstallCommands(goos, none)
		if err != nil || !strings.HasPrefix(cmds[0].String(), want) {
			t.Errorf("%s: %v %v", goos, cmds, err)
		}
	}
	cmds, err := ca.InstallCommands("linux", fedora)
	if err != nil || len(cmds) != 2 || cmds[0].String() != "sudo cp "+ca.CertPath()+" /etc/pki/ca-trust/source/anchors/tenon-local-ca.pem" ||
		cmds[1].String() != "sudo update-ca-trust extract" {
		t.Fatalf("linux: %v %v", cmds, err)
	}
	if _, err := ca.InstallCommands("linux", none); err == nil {
		t.Error("unknown distribution accepted")
	}
	if _, err := ca.InstallCommands("plan9", none); err == nil {
		t.Error("plan9 accepted")
	}
	if cmds, _ := ca.UninstallCommands("darwin", none); !strings.Contains(cmds[0].String(), "delete-certificate -Z "+ca.SHA1()) {
		t.Errorf("darwin uninstall: %v", cmds)
	}
	if cmds, err := ca.UninstallCommands("linux", fedora); err != nil || cmds[0].String() != "sudo rm /etc/pki/ca-trust/source/anchors/tenon-local-ca.pem" {
		t.Errorf("linux uninstall: %v %v", cmds, err)
	}
}

type fakeConn struct{ ip string }

func (c fakeConn) LocalAddr() net.Addr            { return &net.TCPAddr{IP: net.ParseIP(c.ip), Port: 8443} }
func (fakeConn) Read([]byte) (int, error)         { return 0, nil }
func (fakeConn) Write([]byte) (int, error)        { return 0, nil }
func (fakeConn) Close() error                     { return nil }
func (fakeConn) RemoteAddr() net.Addr             { return nil }
func (fakeConn) SetDeadline(time.Time) error      { return nil }
func (fakeConn) SetReadDeadline(time.Time) error  { return nil }
func (fakeConn) SetWriteDeadline(time.Time) error { return nil }
