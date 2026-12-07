// Package devmail turns the e-mail an application sends under tenon dev
// into messages the Dev UI shows, and keeps them in an inbox.
package devmail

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
	"unicode/utf8"
)

const (
	// MaxMessage is the largest message tenon dev takes.
	MaxMessage = 25 << 20
	maxDepth   = 10  // multipart nesting
	maxParts   = 100 // parts of a message
)

// Message is a captured e-mail.
type Message struct {
	ID string
	At time.Time
	// From and To are the envelope: To includes Bcc recipients.
	From string
	To   []string
	// Header is every header, decoded, in order.
	Header      []Field
	Subject     string
	HTML, Text  string
	Attachments []Attachment
	// Raw is the message as sent.
	Raw []byte
	// Err is why the message could not be read in full, "" if it was.
	Err string
}

// Field is a header.
type Field struct{ Name, Value string }

// Attachment is a part that is neither the text nor the HTML.
type Attachment struct {
	Name, ContentType string
	Size              int
	Data              []byte
}

var decoder = mime.WordDecoder{CharsetReader: charsetReader}

// Parse reads a message. It never fails: what it cannot read is in Err,
// and Raw keeps the message as sent.
func Parse(from string, to []string, raw []byte) Message {
	m := Message{From: from, To: to, Raw: raw}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		m.Err = "not a message: " + err.Error()
		return m
	}
	m.Header = headerFields(raw)
	m.Subject = decodeHeader(msg.Header.Get("Subject"))
	p := parser{m: &m}
	if err := p.walk(textproto.MIMEHeader(msg.Header), msg.Body, 0); err != nil {
		p.note(err.Error())
	}
	return m
}

type parser struct {
	m     *Message
	parts int
	notes []string
}

func (p *parser) note(s string) {
	p.notes = append(p.notes, s)
	p.m.Err = strings.Join(p.notes, "; ")
}

var errStop = errors.New("stop")

// walk reads a part: multipart ones part by part, others as text, HTML or
// an attachment.
func (p *parser) walk(h textproto.MIMEHeader, body io.Reader, depth int) error {
	ct, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil {
		ct, params = "text/plain", map[string]string{}
	}
	if strings.HasPrefix(ct, "multipart/") {
		if depth >= maxDepth {
			return fmt.Errorf("multipart nested deeper than %d levels", maxDepth)
		}
		mr := multipart.NewReader(body, params["boundary"])
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return fmt.Errorf("%s: %w", ct, err)
			}
			if p.parts >= maxParts {
				return fmt.Errorf("more than %d parts", maxParts)
			}
			p.parts++
			if err := p.walk(part.Header, part, depth+1); err != nil {
				return err
			}
		}
	}
	data, err := decode(h.Get("Content-Transfer-Encoding"), body)
	if err != nil {
		return err
	}
	_, disp, _ := mime.ParseMediaType(h.Get("Content-Disposition"))
	name := cmpOr(disp["filename"], params["name"])
	attached := strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || name != ""
	switch {
	case !attached && ct == "text/plain" && p.m.Text == "":
		p.m.Text = p.text(data, params["charset"])
	case !attached && ct == "text/html" && p.m.HTML == "":
		p.m.HTML = p.text(data, params["charset"])
	default:
		if name == "" {
			name = fmt.Sprintf("part-%d", p.parts)
		}
		p.m.Attachments = append(p.m.Attachments, Attachment{Name: name, ContentType: ct, Size: len(data), Data: data})
	}
	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// decode undoes the transfer encoding of a part.
func decode(cte string, body io.Reader) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, newlineSkipper{body})
	}
	b, err := io.ReadAll(io.LimitReader(body, MaxMessage))
	if err != nil {
		return b, fmt.Errorf("%s: %w", cte, err)
	}
	return b, nil
}

// newlineSkipper drops line breaks, which base64 bodies hold.
type newlineSkipper struct{ r io.Reader }

func (n newlineSkipper) Read(b []byte) (int, error) {
	k, err := n.r.Read(b)
	j := 0
	for _, c := range b[:k] {
		if c != '\r' && c != '\n' {
			b[j] = c
			j++
		}
	}
	return j, err
}

// text decodes a text part to UTF-8.
func (p *parser) text(b []byte, charset string) string {
	switch strings.ToLower(charset) {
	case "", "utf-8", "us-ascii":
		if !utf8.Valid(b) {
			p.note("text is not valid UTF-8")
			return strings.ToValidUTF8(string(b), "�")
		}
		return string(b)
	case "iso-8859-1", "latin1", "latin-1":
		return latin1(b)
	}
	p.note("charset " + charset + " is shown as is")
	return strings.ToValidUTF8(string(b), "�")
}

func latin1(b []byte) string {
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

func charsetReader(charset string, in io.Reader) (io.Reader, error) {
	switch strings.ToLower(charset) {
	case "iso-8859-1", "latin1", "latin-1":
		b, err := io.ReadAll(in)
		return strings.NewReader(latin1(b)), err
	}
	return nil, fmt.Errorf("charset %s", charset)
}

func decodeHeader(v string) string {
	if d, err := decoder.DecodeHeader(v); err == nil {
		return d
	}
	return v
}

// headerFields reads the header in order, which net/mail does not keep.
func headerFields(raw []byte) []Field {
	head, _, _ := bytes.Cut(raw, []byte("\r\n\r\n"))
	if bytes.Equal(head, raw) {
		head, _, _ = bytes.Cut(raw, []byte("\n\n"))
	}
	var out []Field
	for line := range strings.Lines(string(head)) {
		line = strings.TrimRight(line, "\r\n")
		if (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")) && len(out) > 0 {
			out[len(out)-1].Value += " " + strings.TrimSpace(line)
			continue
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			out = append(out, Field{Name: k, Value: strings.TrimSpace(v)})
		}
	}
	for i := range out {
		out[i].Value = decodeHeader(out[i].Value)
	}
	return out
}
