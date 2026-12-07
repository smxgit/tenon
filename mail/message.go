package mail

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"
)

// Message is an e-mail to send. Give either Template, with its Data, or
// the content itself: Subject and HTML, Text or both.
type Message struct {
	// To, Cc and Bcc are the recipients: addresses such as
	// "zoe@example.com" or "Zoë <zoe@example.com>". Bcc recipients get
	// the message but appear in no header.
	To, Cc, Bcc []string
	// ReplyTo is the address replies go to, "" for the sender.
	ReplyTo string
	// Template is the name of a template of the mail directory, such as
	// "welcome" for mail/welcome.html; Data is what it renders.
	Template string
	Data     any
	// Subject, HTML and Text are the content when Template is "".
	Subject, HTML, Text string
	// Attachments are files sent with the message.
	Attachments []Attachment
}

// Attachment is a file sent with a message.
type Attachment struct {
	// Name is the file name the recipient sees.
	Name string
	// ContentType is its media type; "" means application/octet-stream.
	ContentType string
	Data        []byte
}

// rendered is a message ready to encode: its template, if any, rendered.
type rendered struct {
	To, Cc           []string
	ReplyTo, Subject string
	HTML, Text       string
	Attachments      []Attachment
}

var errLineBreak = errors.New("contains a line break")

// header checks that a header value holds no line break, which would let
// it add headers of its own.
func header(name, v string) error {
	if strings.ContainsAny(v, "\r\n") {
		return fmt.Errorf("mail: %s %w", name, errLineBreak)
	}
	return nil
}

// addresses parses and formats a list of addresses.
func addresses(name string, list []string) (string, error) {
	out := make([]string, 0, len(list))
	for _, a := range list {
		if err := header(name, a); err != nil {
			return "", err
		}
		addr, err := mail.ParseAddress(a)
		if err != nil {
			return "", fmt.Errorf("mail: %s: address %q: %w", name, a, err)
		}
		out = append(out, addr.String())
	}
	return strings.Join(out, ", "), nil
}

// buildMIME encodes a message: the exact bytes sent, with CRLF line ends.
func buildMIME(from string, r rendered, date time.Time, msgID string) ([]byte, error) {
	if len(r.To)+len(r.Cc) == 0 {
		return nil, errors.New("mail: no recipient")
	}
	h := textproto.MIMEHeader{}
	var order []string
	set := func(k, v string) {
		order = append(order, k)
		h.Set(k, v)
	}
	f, err := addresses("from", []string{from})
	if err != nil {
		return nil, err
	}
	set("From", f)
	for _, l := range []struct {
		name string
		list []string
	}{{"To", r.To}, {"Cc", r.Cc}} {
		if len(l.list) == 0 {
			continue
		}
		v, err := addresses(strings.ToLower(l.name), l.list)
		if err != nil {
			return nil, err
		}
		set(l.name, v)
	}
	if r.ReplyTo != "" {
		v, err := addresses("reply-to", []string{r.ReplyTo})
		if err != nil {
			return nil, err
		}
		set("Reply-To", v)
	}
	if err := header("subject", r.Subject); err != nil {
		return nil, err
	}
	if err := header("message id", msgID); err != nil {
		return nil, err
	}
	set("Subject", mime.QEncoding.Encode("utf-8", r.Subject))
	set("Date", date.Format(time.RFC1123Z))
	set("Message-ID", msgID)
	set("MIME-Version", "1.0")

	var body bytes.Buffer
	ct, err := writeContent(&body, r)
	if err != nil {
		return nil, err
	}
	set("Content-Type", ct.contentType)
	if ct.encoding != "" {
		set("Content-Transfer-Encoding", ct.encoding)
	}
	var out bytes.Buffer
	for _, k := range order {
		out.WriteString(fold(k + ": " + h.Get(k)))
		out.WriteString("\r\n")
	}
	out.WriteString("\r\n")
	out.Write(body.Bytes())
	return out.Bytes(), nil
}

type content struct{ contentType, encoding string }

// writeContent writes the body: one text part, text and HTML as
// alternatives, and attachments after them in a mixed message.
func writeContent(w io.Writer, r rendered) (content, error) {
	if len(r.Attachments) == 0 {
		return writeAlternative(w, r)
	}
	mw := multipart.NewWriter(w)
	var inner bytes.Buffer
	c, err := writeAlternative(&inner, r)
	if err != nil {
		return content{}, err
	}
	ph := textproto.MIMEHeader{"Content-Type": {c.contentType}}
	if c.encoding != "" {
		ph.Set("Content-Transfer-Encoding", c.encoding)
	}
	pw, err := mw.CreatePart(ph)
	if err != nil {
		return content{}, err
	}
	pw.Write(inner.Bytes())
	for _, a := range r.Attachments {
		if err := header("attachment name", a.Name); err != nil {
			return content{}, err
		}
		if err := header("attachment type", a.ContentType); err != nil {
			return content{}, err
		}
		typ := a.ContentType
		if typ == "" {
			typ = "application/octet-stream"
		}
		if _, _, err := mime.ParseMediaType(typ); err != nil {
			return content{}, fmt.Errorf("mail: attachment %q: content type %q: %w", a.Name, typ, err)
		}
		pw, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {typ},
			"Content-Transfer-Encoding": {"base64"},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": a.Name})},
		})
		if err != nil {
			return content{}, err
		}
		writeBase64(pw, a.Data)
	}
	if err := mw.Close(); err != nil {
		return content{}, err
	}
	return content{contentType: "multipart/mixed; boundary=" + mw.Boundary()}, nil
}

func writeAlternative(w io.Writer, r rendered) (content, error) {
	if r.HTML == "" {
		return writeText(w, r.Text), nil
	}
	mw := multipart.NewWriter(w)
	for _, p := range []struct{ typ, body string }{{"text/plain", r.Text}, {"text/html", r.HTML}} {
		pw, err := mw.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {p.typ + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return content{}, err
		}
		writeQP(pw, p.body)
	}
	if err := mw.Close(); err != nil {
		return content{}, err
	}
	return content{contentType: "multipart/alternative; boundary=" + mw.Boundary()}, nil
}

func writeText(w io.Writer, text string) content {
	writeQP(w, text)
	return content{contentType: "text/plain; charset=utf-8", encoding: "quoted-printable"}
}

func writeQP(w io.Writer, s string) {
	qw := quotedprintable.NewWriter(w)
	qw.Write([]byte(s))
	qw.Close()
}

// writeBase64 writes data in base64 lines of 76 characters.
func writeBase64(w io.Writer, data []byte) {
	enc := base64.StdEncoding.EncodeToString(data)
	for len(enc) > 76 {
		io.WriteString(w, enc[:76]+"\r\n")
		enc = enc[76:]
	}
	io.WriteString(w, enc+"\r\n")
}

// fold breaks a header line at spaces so that no line passes 78 octets
// (RFC 5322 section 2.2.3): a word longer than that stays whole, still
// far under the 998-octet limit for the headers buildMIME writes.
func fold(line string) string {
	const width = 78
	if len(line) <= width {
		return line
	}
	var b strings.Builder
	n := 0 // octets on the current line
	for i, word := range strings.Split(line, " ") {
		switch {
		case i == 0:
		case n+1+len(word) > width:
			b.WriteString("\r\n")
			n = 0
			fallthrough
		default:
			b.WriteByte(' ')
			n++
		}
		b.WriteString(word)
		n += len(word)
	}
	return b.String()
}
