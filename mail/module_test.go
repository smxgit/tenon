package mail_test

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/internal/devhook"
	"github.com/smxgit/tenon/mail"
)

var files = fstest.MapFS{
	"mail/welcome.html": {Data: []byte(`{{define "subject"}}Welcome, {{.Name}}{{end}}{{define "content"}}{{template "paragraph" args "Text" .Name}}{{end}}`)},
}

const serverYAML = "server:\n  addr: 127.0.0.1:0\nmanagement:\n  addr: 127.0.0.1:0\n"

// install runs the wiring with mail.Module and returns the mailer.
func install(t *testing.T, yaml string, profile string, before func(a *tenon.App)) (*mail.Mailer, error) {
	t.Helper()
	var m *mail.Mailer
	err := tenon.RunContext(context.Background(), func(a *tenon.App) error {
		if before != nil {
			before(a)
		}
		a.Install(mail.Module(files))
		m, _ = a.Lookup[*mail.Mailer]()
		return nil
	}, tenon.WithConfig(config.Options{
		FS:  fstest.MapFS{"application.yaml": {Data: []byte(yaml)}},
		Env: []string{"TENON_PROFILE=" + profile, "TENON_INSPECT=routes"}, Args: []string{}, SecretDirs: []string{},
	}), tenon.WithLogOutput(io.Discard), tenon.WithInspectOutput(io.Discard))
	return m, err
}

func TestModuleConfig(t *testing.T) {
	for _, c := range []struct{ name, yaml, want string }{
		{"no from", "mail:\n  smtp:\n    host: smtp.example.com\n", "mail.from"},
		{"bad from", "mail:\n  from: not an address\n  smtp:\n    host: smtp.example.com\n", "mail.from"},
		{"bad tls", "mail:\n  from: shop@example.com\n  smtp:\n    host: smtp.example.com\n    tls: maybe\n", "mail.smtp.tls"},
		{"bad color", "mail:\n  from: shop@example.com\n  smtp:\n    host: smtp.example.com\n  theme:\n    color: red\n", "mail.theme.color"},
	} {
		if _, err := install(t, serverYAML+c.yaml, "dev", nil); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
	m, err := install(t, serverYAML+"mail:\n  from: Shop <shop@example.com>\n  smtp:\n    host: smtp.example.com\n    tls: none\n", "dev", nil)
	if err != nil || m == nil {
		t.Errorf("valid dev config: %v %v", m, err)
	}
}

func TestModuleRefusesClearTextOutsideDev(t *testing.T) {
	_, err := install(t, "server:\n  addr: 127.0.0.1:0\n  tls:\n    mode: off\n  trusted-proxies: [10.0.0.0/8]\nmanagement:\n  addr: 127.0.0.1:0\nmail:\n  from: shop@example.com\n  smtp:\n    host: smtp.example.com\n    tls: none\n", "prod", nil)
	if err == nil || !strings.Contains(err.Error(), "mail.smtp.tls") {
		t.Errorf("err = %v", err)
	}
}

func TestCaptureInsteadOfSMTP(t *testing.T) {
	devhook.Enable()
	var from string
	var to []string
	var raw []byte
	m, err := install(t, serverYAML+"mail:\n  from: Shop <shop@example.com>\n", "dev", func(a *tenon.App) {
		devhook.SetCapture(a, func(_ context.Context, f string, rcpt []string, b []byte) error {
			from, to, raw = f, rcpt, b
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Send(context.Background(), mail.Message{To: []string{"zoe@example.com"}, Bcc: []string{"b@example.com"}, Template: "welcome", Data: map[string]any{"Name": "Zoë"}}); err != nil {
		t.Fatal(err)
	}
	if from != "shop@example.com" || strings.Join(to, ",") != "zoe@example.com,b@example.com" {
		t.Errorf("envelope %q %v", from, to)
	}
	if !bytes.Contains(raw, []byte("Subject: =?utf-8?q?Welcome,_Zo=C3=AB?=")) || !bytes.Contains(raw, []byte("MIME-Version: 1.0")) {
		t.Errorf("raw:\n%s", raw)
	}
}

// In the dev profile, without tenon dev and without a host (an
// application's own tests, a plain go run), the application starts; only
// Send fails, naming the key. Elsewhere the host is required at startup.
func TestNoHost(t *testing.T) {
	m, err := install(t, serverYAML+"mail:\n  from: shop@example.com\n", "dev", nil)
	if err != nil || m == nil {
		t.Fatalf("dev without host: %v", err)
	}
	err = m.Send(context.Background(), mail.Message{To: []string{"zoe@example.com"}, Template: "welcome", Data: map[string]any{"Name": "Z"}})
	if err == nil || !strings.Contains(err.Error(), "mail.smtp.host") {
		t.Errorf("Send without host: %v", err)
	}
	_, err = install(t, "server:\n  addr: 127.0.0.1:0\n  tls:\n    mode: off\n  trusted-proxies: [10.0.0.0/8]\nmanagement:\n  addr: 127.0.0.1:0\nmail:\n  from: shop@example.com\n", "prod", nil)
	if err == nil || !strings.Contains(err.Error(), "mail.smtp.host") {
		t.Errorf("prod without host: %v", err)
	}
}
