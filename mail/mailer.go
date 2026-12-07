package mail

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/devhook"
)

// Mailer sends e-mail. mail.Module provides it: a.Need[*mail.Mailer]().
// It is safe for concurrent use.
type Mailer struct {
	from      string // the From header
	fromAddr  string // the envelope sender
	smtp      smtpConfig
	password  string
	templates *templates
	capture   devhook.CaptureFunc
	tlsConfig *tls.Config // nil: the system roots; tests set it
}

// Send renders msg and sends it: with SMTP, or into the Dev UI under
// tenon dev. It returns once the server has accepted the message.
func (m *Mailer) Send(ctx context.Context, msg Message) error {
	r := rendered{To: msg.To, Cc: msg.Cc, ReplyTo: msg.ReplyTo, Attachments: msg.Attachments}
	switch {
	case msg.Template != "":
		if msg.Subject != "" || msg.HTML != "" || msg.Text != "" {
			return errors.New("mail: a message has either a Template or its Subject, HTML and Text")
		}
		var err error
		r.Subject, r.HTML, r.Text, err = m.templates.render(msg.Template, msg.Data)
		if err != nil {
			return err
		}
	case msg.HTML == "" && msg.Text == "":
		return errors.New("mail: a message needs a Template, HTML or Text")
	default:
		r.Subject, r.HTML, r.Text = msg.Subject, msg.HTML, msg.Text
		if r.Text == "" {
			r.Text = textFromHTML(r.HTML)
		}
	}
	var rcpt []string
	for _, list := range [][]string{msg.To, msg.Cc, msg.Bcc} {
		for _, a := range list {
			if err := header("recipient", a); err != nil {
				return err
			}
			addr, err := netmail.ParseAddress(a)
			if err != nil {
				return fmt.Errorf("mail: recipient: address %q: %w", a, err)
			}
			rcpt = append(rcpt, addr.Address)
		}
	}
	raw, err := buildMIME(m.from, r, time.Now(), m.messageID())
	if err != nil {
		return err
	}
	if m.capture != nil {
		return m.capture(ctx, m.fromAddr, rcpt, raw)
	}
	if m.smtp.Host == "" {
		return errors.New("mail: not sent: mail.smtp.host is not set (tenon dev captures messages instead)")
	}
	return m.sendSMTP(ctx, rcpt, raw)
}

// messageID is a unique Message-ID in the sender's domain.
func (m *Mailer) messageID() string {
	b := make([]byte, 16)
	rand.Read(b)
	domain := "localhost"
	if _, d, ok := strings.Cut(m.fromAddr, "@"); ok {
		domain = d
	}
	return "<" + hex.EncodeToString(b) + "@" + domain + ">"
}

// preview renders a template with its sample data, for the Dev UI.
func (m *Mailer) preview(name string) (devhook.Preview, bool) {
	if _, ok := m.templates.html[name]; !ok {
		return devhook.Preview{}, false
	}
	p := devhook.Preview{Name: name}
	data, err := m.templates.sample(name)
	if err == nil {
		p.Subject, p.HTML, p.Text, err = m.templates.render(name, data)
	}
	if err != nil {
		p.Error = err.Error()
	}
	return p, true
}
