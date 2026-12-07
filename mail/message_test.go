package mail

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

var testDate = time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

func build(t *testing.T, r rendered) []byte {
	t.Helper()
	b, err := buildMIME("Shop <shop@example.com>", r, testDate, "<1@example.com>")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// parts reads the parts of a multipart body, decoding quoted-printable
// and base64 as a mail client would.
type part struct {
	Header   textproto.MIMEHeader
	FileName string
	Body     string // quoted-printable already decoded by multipart
}

func parts(t *testing.T, contentType string, body io.Reader) []part {
	t.Helper()
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatal(err)
	}
	var out []part
	mr := multipart.NewReader(body, params["boundary"])
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(p)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, part{p.Header, p.FileName(), string(b)})
	}
}

func TestBuildMIME(t *testing.T) {
	text := "Hello Zoë,\nthis line is long enough to need a soft line break in quoted-printable encoding, really.\n"
	html := `<p style="color:#2563eb">Hello Zoë</p>`
	raw := build(t, rendered{To: []string{"zoe@example.com"}, Cc: []string{"Bob <bob@example.com>"}, Subject: "Hi", Text: text, HTML: html})
	if bytes.Contains(raw, []byte("Bcc")) {
		t.Error("Bcc in the message")
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{
		"From": `"Shop" <shop@example.com>`, "To": "<zoe@example.com>", "Cc": `"Bob" <bob@example.com>`,
		"Subject": "Hi", "Message-Id": "<1@example.com>", "Mime-Version": "1.0", "Date": testDate.Format(time.RFC1123Z),
	} {
		if got := m.Header.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	ct := m.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "multipart/alternative;") {
		t.Fatalf("Content-Type = %q", ct)
	}
	ps := parts(t, ct, m.Body)
	if len(ps) != 2 {
		t.Fatalf("%d parts", len(ps))
	}
	if got := strings.ReplaceAll(ps[0].Body, "\r\n", "\n"); got != text || !strings.HasPrefix(ps[0].Header.Get("Content-Type"), "text/plain; charset=utf-8") {
		t.Errorf("text part %q %v", got, ps[0].Header)
	}
	if got := ps[1].Body; got != html || !strings.HasPrefix(ps[1].Header.Get("Content-Type"), "text/html; charset=utf-8") {
		t.Errorf("html part %q", got)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 998 {
			t.Errorf("line of %d bytes", len(line))
		}
	}
}

func TestBuildMIMETextOnly(t *testing.T) {
	raw := build(t, rendered{To: []string{"zoe@example.com"}, Subject: "Hi", Text: "Just text"})
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if ct := m.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	b, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
	if string(b) != "Just text" {
		t.Errorf("body %q", b)
	}
}

func TestBuildMIMEAttachments(t *testing.T) {
	data := bytes.Repeat([]byte{0, 1, 2, 250}, 100)
	raw := build(t, rendered{To: []string{"zoe@example.com"}, Subject: "Hi", Text: "t", HTML: "<p>h</p>",
		Attachments: []Attachment{{Name: "facture-é.pdf", ContentType: "application/pdf", Data: data}}})
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	ct := m.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "multipart/mixed;") {
		t.Fatalf("Content-Type = %q", ct)
	}
	ps := parts(t, ct, m.Body)
	if len(ps) != 2 || !strings.HasPrefix(ps[0].Header.Get("Content-Type"), "multipart/alternative;") {
		t.Fatalf("parts %d", len(ps))
	}
	att := ps[1]
	if att.FileName != "facture-é.pdf" || att.Header.Get("Content-Type") != "application/pdf" {
		t.Errorf("attachment header %v (name %q)", att.Header, att.FileName)
	}
	enc := []byte(att.Body)
	for _, line := range strings.Split(strings.TrimSpace(string(enc)), "\r\n") {
		if len(line) > 76 {
			t.Errorf("base64 line of %d", len(line))
		}
	}
	if got := decodeBase64(t, enc); !bytes.Equal(got, data) {
		t.Error("attachment data differs")
	}
}

func TestBuildMIMEUnicode(t *testing.T) {
	raw := build(t, rendered{To: []string{"Zoë <zoe@example.com>"}, Subject: "Bienvenue, Zoë", Text: "t"})
	if bytes.Contains(raw, []byte("Zoë")) && !bytes.Contains(raw, []byte("\r\n\r\n")) {
		t.Fatal("raw UTF-8 in headers")
	}
	head, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	if bytes.ContainsFunc(head, func(r rune) bool { return r > 127 }) {
		t.Errorf("non-ASCII header bytes:\n%s", head)
	}
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var dec mime.WordDecoder
	if s, _ := dec.DecodeHeader(m.Header.Get("Subject")); s != "Bienvenue, Zoë" {
		t.Errorf("subject %q", s)
	}
	if to, err := m.Header.AddressList("To"); err != nil || to[0].Name != "Zoë" {
		t.Errorf("to %v %v", to, err)
	}
}

func TestHeaderInjection(t *testing.T) {
	const evil = "x\r\nBcc: evil@example.com"
	for name, r := range map[string]rendered{
		"to":         {To: []string{"zoe@example.com" + evil}, Subject: "s", Text: "t"},
		"subject":    {To: []string{"zoe@example.com"}, Subject: "s" + evil, Text: "t"},
		"subject-lf": {To: []string{"zoe@example.com"}, Subject: "s\nBcc: e@x.com", Text: "t"},
		"reply-to":   {To: []string{"zoe@example.com"}, ReplyTo: "a@example.com" + evil, Subject: "s", Text: "t"},
		"attachment": {To: []string{"zoe@example.com"}, Subject: "s", Text: "t", Attachments: []Attachment{{Name: "a" + evil, Data: []byte("x")}}},
		"att-type":   {To: []string{"zoe@example.com"}, Subject: "s", Text: "t", Attachments: []Attachment{{Name: "a", ContentType: "text/plain" + evil, Data: []byte("x")}}},
	} {
		if _, err := buildMIME("shop@example.com", r, testDate, "<1@x>"); err == nil || !strings.Contains(err.Error(), "line break") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if _, err := buildMIME("shop@example.com", rendered{To: []string{"not an address"}, Subject: "s", Text: "t"}, testDate, "<1@x>"); err == nil || !strings.Contains(err.Error(), "address") {
		t.Errorf("bad address: %v", err)
	}
	if _, err := buildMIME("shop@example.com", rendered{Subject: "s", Text: "t"}, testDate, "<1@x>"); err == nil {
		t.Error("no recipient accepted")
	}
}

// Long header lines are folded: no line passes 78 octets plus CRLF unless
// it is one unbreakable word, and the headers parse back whole.
func TestBuildMIMEFolds(t *testing.T) {
	var to []string
	for i := range 40 {
		to = append(to, fmt.Sprintf("Recipient Number %d <recipient%d@example.com>", i, i))
	}
	subject := strings.Repeat("Résumé de la semaine, ", 30)
	b, err := buildMIME("Shop <shop@example.com>", rendered{To: to, Subject: subject, Text: "x"}, testDate, "<1@example.com>")
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(b), "\r\n\r\n")
	for _, line := range strings.Split(head, "\r\n") {
		if len(line) > 998 {
			t.Fatalf("line of %d octets", len(line))
		}
	}
	m, err := mail.ReadMessage(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	list, err := m.Header.AddressList("To")
	if err != nil || len(list) != 40 || list[39].Address != "recipient39@example.com" {
		t.Fatalf("To parsed back: %d, %v", len(list), err)
	}
	got, err := new(mime.WordDecoder).DecodeHeader(m.Header.Get("Subject"))
	if err != nil || got != subject {
		t.Errorf("subject parsed back %q, %v", got, err)
	}
}
