package mail

import (
	"fmt"
	"io/fs"
	netmail "net/mail"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/internal/devhook"
)

// mailConfig is mail: how the mailer sends.
type mailConfig struct {
	// SMTP is the server messages go through.
	SMTP smtpConfig `cfg:"smtp"`
	// From is the sender of every message, such as
	// "Shop <shop@example.com>".
	From string `cfg:"from" validate:"required"`
	// Theme is the look of the blocks.
	Theme themeConfig `cfg:"theme"`
}

// smtpConfig is mail.smtp.
type smtpConfig struct {
	// Host is the SMTP server. Required, except in the dev profile: tenon
	// dev captures every message, and elsewhere Send fails without it.
	Host string `cfg:"host"`
	// Port is its port; unset, 465 for implicit TLS and 587 otherwise.
	Port int `cfg:"port"`
	// Username and Password authenticate, over TLS only.
	Username string                `cfg:"username"`
	Password config.Secret[string] `cfg:"password"`
	// TLS is starttls, tls (implicit, usually port 465) or none, which
	// only the dev profile accepts.
	TLS string `cfg:"tls" default:"starttls"`
}

// port is the port to dial: Port, or the usual one for the TLS mode.
func (c smtpConfig) port() int {
	switch {
	case c.Port != 0:
		return c.Port
	case c.TLS == "tls":
		return 465
	}
	return 587
}

// Module returns the mail module. fsys holds the mail directory, as
// //go:embed mail gives it: the templates are fsys's mail/*.html. The
// module provides a *Mailer: a.Need[*mail.Mailer]().
func Module(fsys fs.FS) tenon.Module { return module{fsys} }

type module struct{ fsys fs.FS }

// Install binds mail, loads the templates and provides the Mailer.
func (mod module) Install(a *tenon.App) error {
	c, err := config.BindErr[mailConfig](a.Config(), "mail")
	if err != nil {
		return err
	}
	from, err := netmail.ParseAddress(c.From)
	if err != nil {
		return fmt.Errorf("mail.from: %q: %w", c.From, err)
	}
	capture := devhook.Capture(a)
	switch c.SMTP.TLS {
	case "starttls", "tls":
	case "none":
		if !a.Config().Active("dev") {
			return fmt.Errorf("mail.smtp.tls: none sends in clear text, which only the dev profile accepts")
		}
	default:
		return fmt.Errorf("mail.smtp.tls: %q is not starttls, tls or none", c.SMTP.TLS)
	}
	// The dev profile starts without a host, for the application's own
	// tests and a plain go run: only Send fails.
	if capture == nil && c.SMTP.Host == "" && !a.Config().Active("dev") {
		return fmt.Errorf("mail.smtp.host is required: the SMTP server that sends (tenon dev captures messages instead)")
	}
	if c.Theme.Name == "" {
		c.Theme.Name = from.Name
	}
	sub, err := fs.Sub(mod.fsys, "mail")
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	ts, err := loadTemplates(sub, c.Theme)
	if err != nil {
		return err
	}
	m := &Mailer{
		from: from.String(), fromAddr: from.Address, smtp: c.SMTP, password: c.SMTP.Password.Value(),
		templates: ts, capture: capture,
	}
	a.Provide(m)
	devhook.SetMail(a, devhook.MailSource{Names: ts.names, Render: m.preview})
	return nil
}
