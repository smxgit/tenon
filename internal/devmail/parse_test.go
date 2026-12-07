package devmail

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// fixture is a message as package mail builds it: mixed, with text and
// HTML as alternatives, and an attachment.
const fixture = "From: \"Shop\" <shop@example.com>\r\n" +
	"To: =?utf-8?q?Zo=C3=AB?= <zoe@example.com>\r\n" +
	"Subject: =?utf-8?q?Bienvenue,_Zo=C3=AB?=\r\n" +
	"Date: Mon, 07 Dec 2026 10:00:00 +0000\r\n" +
	"Message-ID: <1@example.com>\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=outer\r\n" +
	"\r\n" +
	"--outer\r\n" +
	"Content-Type: multipart/alternative; boundary=inner\r\n" +
	"\r\n" +
	"--inner\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"Content-Transfer-Encoding: quoted-printable\r\n" +
	"\r\n" +
	"Hello Zo=C3=AB,\r\nwelcome.\r\n" +
	"--inner\r\n" +
	"Content-Type: text/html; charset=utf-8\r\n" +
	"Content-Transfer-Encoding: quoted-printable\r\n" +
	"\r\n" +
	"<p style=3D\"color:red\">Hello Zo=C3=AB</p>\r\n" +
	"--inner--\r\n" +
	"--outer\r\n" +
	"Content-Type: application/pdf\r\n" +
	"Content-Transfer-Encoding: base64\r\n" +
	"Content-Disposition: attachment; filename*=utf-8''facture-%C3%A9.pdf\r\n" +
	"\r\n" +
	"AAEC+g==\r\n" +
	"--outer--\r\n"

func TestParseRoundTrip(t *testing.T) {
	m := Parse("shop@example.com", []string{"zoe@example.com", "hidden@example.com"}, []byte(fixture))
	if m.Err != "" {
		t.Fatal(m.Err)
	}
	if m.Subject != "Bienvenue, Zoë" {
		t.Errorf("subject %q", m.Subject)
	}
	// The CRLF before a boundary belongs to the boundary.
	if m.Text != "Hello Zoë,\r\nwelcome." {
		t.Errorf("text %q", m.Text)
	}
	if m.HTML != `<p style="color:red">Hello Zoë</p>` {
		t.Errorf("html %q", m.HTML)
	}
	if len(m.Attachments) != 1 || m.Attachments[0].Name != "facture-é.pdf" || m.Attachments[0].ContentType != "application/pdf" ||
		!bytes.Equal(m.Attachments[0].Data, []byte{0, 1, 2, 250}) {
		t.Errorf("attachments %+v", m.Attachments)
	}
	var names []string
	for _, f := range m.Header {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "From,To,Subject,Date,Message-ID,MIME-Version,Content-Type" {
		t.Errorf("header order %v", names)
	}
	if m.Header[1].Value != "Zoë <zoe@example.com>" {
		t.Errorf("To decoded = %q", m.Header[1].Value)
	}
	if m.From != "shop@example.com" || len(m.To) != 2 || string(m.Raw) != fixture {
		t.Errorf("envelope or raw lost")
	}
}

func TestParseTextOnly(t *testing.T) {
	m := Parse("a@x.test", []string{"b@y.test"}, []byte("Subject: plain\r\nContent-Type: text/plain; charset=utf-8\r\n\r\nJust text"))
	if m.Err != "" || m.Text != "Just text" || m.HTML != "" || m.Subject != "plain" {
		t.Errorf("%+v", m)
	}
	m = Parse("a@x.test", nil, []byte("Subject: none\r\n\r\nNo content type"))
	if m.Err != "" || m.Text != "No content type" {
		t.Errorf("default type: %+v", m)
	}
}

func TestParseBroken(t *testing.T) {
	m := Parse("a@x.test", nil, []byte("not a message"))
	if m.Err == "" || string(m.Raw) != "not a message" {
		t.Errorf("%+v", m)
	}
	m = Parse("a@x.test", nil, []byte("Subject: x\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nunterminated"))
	if m.Err == "" {
		t.Error("an unterminated multipart parses")
	}
}

func nested(depth int) string {
	var b strings.Builder
	b.WriteString("Subject: deep\r\nContent-Type: multipart/mixed; boundary=b0\r\n\r\n")
	for i := 0; i < depth; i++ {
		fmt.Fprintf(&b, "--b%d\r\nContent-Type: multipart/mixed; boundary=b%d\r\n\r\n", i, i+1)
	}
	fmt.Fprintf(&b, "--b%d\r\nContent-Type: text/plain\r\n\r\nleaf\r\n", depth)
	for i := depth; i >= 0; i-- {
		fmt.Fprintf(&b, "--b%d--\r\n", i)
	}
	return b.String()
}

func TestParseLimits(t *testing.T) {
	if m := Parse("", nil, []byte(nested(3))); m.Err != "" || m.Text != "leaf" {
		t.Errorf("depth 3: %+v", m)
	}
	m := Parse("", nil, []byte(nested(20)))
	if !strings.Contains(m.Err, "nested") {
		t.Errorf("depth 20: err %q", m.Err)
	}
	var b strings.Builder
	b.WriteString("Subject: many\r\nContent-Type: multipart/mixed; boundary=b\r\n\r\n")
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&b, "--b\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=f%d\r\n\r\nx\r\n", i)
	}
	b.WriteString("--b--\r\n")
	m = Parse("", nil, []byte(b.String()))
	if len(m.Attachments) != maxParts || !strings.Contains(m.Err, "parts") {
		t.Errorf("150 parts: %d attachments, err %q", len(m.Attachments), m.Err)
	}
}

func FuzzParse(f *testing.F) {
	f.Add([]byte(fixture))
	f.Add([]byte(nested(4)))
	f.Add([]byte("Subject: =?utf-8?b?w6k=?=\r\n\r\nx"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		m := Parse("a@x.test", []string{"b@y.test"}, raw)
		if !bytes.Equal(m.Raw, raw) {
			t.Error("raw changed")
		}
	})
}
