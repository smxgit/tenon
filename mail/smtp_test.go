package mail

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"math/big"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// testCert is a self-signed certificate for 127.0.0.1, and a pool that
// trusts it.
func testCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pool
}

// smtpServer is a minimal SMTP server that records what it receives.
type smtpServer struct {
	ln       net.Listener
	starttls bool // offer STARTTLS
	silent   bool // never answer
	cert     tls.Certificate

	mu       sync.Mutex
	from     string
	to       []string
	data     string
	auth     bool
	authTLS  bool // AUTH came over TLS
	sawMail  bool
	commands []string
}

func newSMTPServer(t *testing.T, s *smtpServer, implicit bool) (*smtpServer, *x509.CertPool) {
	t.Helper()
	cert, pool := testCert(t)
	s.cert = cert
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if implicit {
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}})
	}
	s.ln = ln
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c, implicit)
		}
	}()
	return s, pool
}

func (s *smtpServer) port() int { return s.ln.Addr().(*net.TCPAddr).Port }

func (s *smtpServer) serve(c net.Conn, secure bool) {
	defer c.Close()
	if s.silent {
		bufio.NewReader(c).ReadByte() // until the client gives up
		return
	}
	tp := textproto.NewConn(c)
	tp.PrintfLine("220 test ESMTP")
	for {
		line, err := tp.ReadLine()
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.Fields(line + " x")[0])
		s.mu.Lock()
		s.commands = append(s.commands, cmd)
		s.mu.Unlock()
		switch cmd {
		case "EHLO", "HELO":
			if s.starttls && !secure {
				tp.PrintfLine("250-test")
				tp.PrintfLine("250-STARTTLS")
			} else {
				tp.PrintfLine("250-test")
			}
			tp.PrintfLine("250 AUTH PLAIN")
		case "STARTTLS":
			tp.PrintfLine("220 go ahead")
			tc := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{s.cert}})
			if tc.Handshake() != nil {
				return
			}
			c, secure, tp = tc, true, textproto.NewConn(tc)
		case "AUTH":
			s.mu.Lock()
			s.auth, s.authTLS = true, secure
			s.mu.Unlock()
			tp.PrintfLine("235 ok")
		case "MAIL":
			s.mu.Lock()
			s.sawMail, s.from = true, strings.TrimSuffix(strings.TrimPrefix(line[len("MAIL FROM:"):], "<"), ">")
			s.mu.Unlock()
			tp.PrintfLine("250 ok")
		case "RCPT":
			s.mu.Lock()
			s.to = append(s.to, strings.TrimSuffix(strings.TrimPrefix(line[len("RCPT TO:"):], "<"), ">"))
			s.mu.Unlock()
			tp.PrintfLine("250 ok")
		case "DATA":
			tp.PrintfLine("354 go")
			b, err := tp.ReadDotBytes()
			if err != nil {
				return
			}
			s.mu.Lock()
			s.data = string(b)
			s.mu.Unlock()
			tp.PrintfLine("250 queued")
		case "QUIT":
			tp.PrintfLine("221 bye")
			return
		default:
			tp.PrintfLine("250 ok")
		}
	}
}

func testMailer(t *testing.T, srv *smtpServer, pool *x509.CertPool, mode string) *Mailer {
	t.Helper()
	ts := testTemplates(t)
	return &Mailer{
		from: "Shop <shop@example.com>", fromAddr: "shop@example.com", templates: ts,
		smtp:      smtpConfig{Host: "127.0.0.1", Port: srv.port(), Username: "u", TLS: mode},
		password:  "p",
		tlsConfig: &tls.Config{RootCAs: pool},
	}
}

var msg = Message{To: []string{"zoe@example.com"}, Cc: []string{"cc@example.com"}, Bcc: []string{"hidden@example.com"},
	Template: "welcome", Data: map[string]any{"Name": "Zoë", "URL": "https://x.test/c"}}

func TestSendSTARTTLS(t *testing.T) {
	srv, pool := newSMTPServer(t, &smtpServer{starttls: true}, false)
	if err := testMailer(t, srv, pool, "starttls").Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.from != "shop@example.com" || strings.Join(srv.to, ",") != "zoe@example.com,cc@example.com,hidden@example.com" {
		t.Errorf("envelope %q %v", srv.from, srv.to)
	}
	if !srv.auth || !srv.authTLS {
		t.Error("AUTH not over TLS")
	}
	if strings.Contains(srv.data, "hidden@example.com") || !strings.Contains(srv.data, "Subject: =?utf-8?q?Welcome,_Zo=C3=AB?=") {
		t.Errorf("data:\n%s", srv.data)
	}
}

func TestSendRefusesWithoutSTARTTLS(t *testing.T) {
	srv, pool := newSMTPServer(t, &smtpServer{}, false)
	err := testMailer(t, srv, pool, "starttls").Send(context.Background(), msg)
	if err == nil || !strings.Contains(err.Error(), "STARTTLS") {
		t.Fatalf("err = %v", err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.auth || srv.sawMail {
		t.Errorf("sent in clear text: %v", srv.commands)
	}
}

func TestSendImplicitTLS(t *testing.T) {
	srv, pool := newSMTPServer(t, &smtpServer{}, true)
	if err := testMailer(t, srv, pool, "tls").Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !srv.authTLS || srv.data == "" {
		t.Error("not sent over TLS")
	}
}

func TestSendUntrustedCertificate(t *testing.T) {
	srv, _ := newSMTPServer(t, &smtpServer{starttls: true}, false)
	m := testMailer(t, srv, x509.NewCertPool(), "starttls")
	if err := m.Send(context.Background(), msg); err == nil {
		t.Fatal("untrusted certificate accepted")
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.auth || srv.sawMail {
		t.Error("sent after a failed handshake")
	}
}

func TestSendContext(t *testing.T) {
	srv, pool := newSMTPServer(t, &smtpServer{silent: true}, false)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := testMailer(t, srv, pool, "starttls").Send(ctx, msg)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Errorf("err = %v after %v", err, time.Since(start))
	}
}

func TestSendWithoutTemplate(t *testing.T) {
	srv, pool := newSMTPServer(t, &smtpServer{starttls: true}, false)
	m := testMailer(t, srv, pool, "starttls")
	if err := m.Send(context.Background(), Message{To: []string{"zoe@example.com"}, Subject: "Export", HTML: "<p>Ready <b>now</b></p>"}); err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	data := srv.data
	srv.mu.Unlock()
	if !strings.Contains(data, "text/plain") || !strings.Contains(data, "Ready now") {
		t.Errorf("no derived text part:\n%s", data)
	}
	for _, bad := range []Message{
		{To: []string{"zoe@example.com"}, Subject: "empty"},
		{To: []string{"zoe@example.com"}, Template: "welcome", Subject: "both", Data: map[string]any{"Name": "Z", "URL": "u"}},
		{Bcc: []string{"bad\r\naddress@x.com"}, To: []string{"zoe@example.com"}, Subject: "s", Text: "t"},
	} {
		if err := m.Send(context.Background(), bad); err == nil {
			t.Errorf("%+v sent", bad)
		}
	}
}

// An unset port follows the TLS mode: 465 for implicit TLS, 587 otherwise.
func TestDefaultPort(t *testing.T) {
	for _, c := range []struct {
		cfg  smtpConfig
		want int
	}{
		{smtpConfig{TLS: "tls"}, 465},
		{smtpConfig{TLS: "starttls"}, 587},
		{smtpConfig{TLS: "none"}, 587},
		{smtpConfig{TLS: "tls", Port: 2465}, 2465},
	} {
		if got := c.cfg.port(); got != c.want {
			t.Errorf("%+v: port %d, want %d", c.cfg, got, c.want)
		}
	}
}

// Send checks every header before anything leaves: a line break in any
// address or in the subject is an error, and the capture never runs.
func TestSendRefusesInjection(t *testing.T) {
	m := &Mailer{from: "Shop <shop@example.com>", fromAddr: "shop@example.com", templates: testTemplates(t)}
	m.capture = func(context.Context, string, []string, []byte) error {
		t.Error("captured a message with a line break in a header")
		return nil
	}
	for _, bad := range []Message{
		{To: []string{"Zoë\r\nBcc: x@evil.test <zoe@example.com>"}, Subject: "s", Text: "t"},
		{To: []string{"zoe@example.com"}, Cc: []string{"a@b.com\nX: y"}, Subject: "s", Text: "t"},
		{To: []string{"zoe@example.com"}, Bcc: []string{"a@b.com\r"}, Subject: "s", Text: "t"},
		{To: []string{"zoe@example.com"}, ReplyTo: "a@b.com\r\nX: y", Subject: "s", Text: "t"},
		{To: []string{"zoe@example.com"}, Subject: "s\r\nBcc: x@evil.test", Text: "t"},
		{To: []string{"zoe@example.com"}, Subject: "s", Text: "t", Attachments: []Attachment{{Name: "a\r\n.pdf", Data: []byte("x")}}},
		{To: []string{"zoe@example.com"}, Template: "welcome", Data: map[string]any{"Name": "Z\r\nBcc: x@evil.test", "URL": "u"}},
	} {
		if err := m.Send(context.Background(), bad); err == nil || !strings.Contains(err.Error(), "line break") {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}
