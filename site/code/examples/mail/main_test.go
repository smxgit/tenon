package main

import (
	"bufio"
	"mime"
	"mime/multipart"
	"net"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
)

// smtpServer is a minimal SMTP server that keeps what it receives.
type smtpServer struct {
	addr     string
	mu       sync.Mutex
	messages []string
}

func newSMTP(t *testing.T) *smtpServer {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	s := &smtpServer{addr: l.Addr().String()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *smtpServer) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	say := func(line string) { c.Write([]byte(line + "\r\n")) }
	say("220 test")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		switch cmd := strings.ToUpper(strings.Fields(line + " x")[0]); cmd {
		case "EHLO", "HELO":
			say("250 test")
		case "DATA":
			say("354 go on")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(strings.TrimPrefix(l, "."))
			}
			s.mu.Lock()
			s.messages = append(s.messages, b.String())
			s.mu.Unlock()
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (s *smtpServer) last(t *testing.T) *mail.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.messages) == 0 {
		t.Fatal("no message received")
	}
	m, err := mail.ReadMessage(strings.NewReader(s.messages[len(s.messages)-1]))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// parts returns the text and HTML parts of a message.
func parts(t *testing.T, m *mail.Message) (text, html string) {
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		b := new(strings.Builder)
		buf := make([]byte, 4096)
		for {
			n, err := p.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		if strings.HasPrefix(p.Header.Get("Content-Type"), "text/html") {
			html = b.String()
		} else {
			text = b.String()
		}
	}
	return text, html
}

func start(t *testing.T) (string, *smtpServer) {
	t.Helper()
	srv := newSMTP(t)
	host, port, _ := net.SplitHostPort(srv.addr)
	p, _ := strconv.Atoi(port)
	app, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Keys: []string{
		"mail.smtp.host=" + host, "mail.smtp.port=" + strconv.Itoa(p), "mail.smtp.tls=none", "mail.smtp.username=",
	}})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL, srv
}

// The template renders the subject, the blocks and a text part.
func TestTemplate(t *testing.T) {
	base, srv := start(t)
	r := sitetest.Send(t, "POST", base+"/orders", "application/json", `{"name":"Ada","email":"ada@example.com","number":"A-1042"}`)
	if r.Status != 204 {
		t.Fatalf("order = %d %s", r.Status, r.Body)
	}
	m := srv.last(t)
	if m.Header.Get("Subject") != "Your order A-1042" || m.Header.Get("To") != "<ada@example.com>" || !strings.Contains(m.Header.Get("From"), "shop@example.com") {
		t.Errorf("headers = %v", m.Header)
	}
	text, html := parts(t, m)
	if !strings.Contains(html, `href="https://shop.example.com/orders/A-1042"`) || !strings.Contains(html, "#0f766e") {
		t.Errorf("html part:\n%s", html)
	}
	if !strings.Contains(text, "Hello Ada, we are preparing order A-1042.") || !strings.Contains(text, "https://shop.example.com/orders/A-1042") || strings.Contains(text, "<") {
		t.Errorf("text part:\n%s", text)
	}
}

// A message without a template; the reply goes to the visitor.
func TestPlain(t *testing.T) {
	base, srv := start(t)
	r := sitetest.Send(t, "POST", base+"/contact", "application/json", `{"email":"zoe@example.com","message":"Do you sell teapots?"}`)
	if r.Status != 204 {
		t.Fatalf("contact = %d %s", r.Status, r.Body)
	}
	m := srv.last(t)
	if m.Header.Get("Reply-To") != "<zoe@example.com>" || m.Header.Get("Subject") != "A message from the website" {
		t.Errorf("headers = %v", m.Header)
	}
}

// Outside the dev profile, clear-text SMTP is refused at start.
func TestTLSRequired(t *testing.T) {
	_, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets,
		Env:  []string{"TENON_PROFILE=prod"},
		Keys: []string{"mail.smtp.tls=none", "server.tls.mode=off", "server.trusted-proxies=127.0.0.1/32"}})
	if err == nil || !strings.Contains(err.Error(), "mail.smtp.tls: none sends in clear text, which only the dev profile accepts") {
		t.Errorf("err = %v", err)
	}
}
