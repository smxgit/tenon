package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"os"
	"strconv"
	"time"
)

// sendSMTP sends raw to rcpt through the SMTP server. With starttls, a
// server that does not offer STARTTLS gets nothing: no credentials, no
// message.
func (m *Mailer) sendSMTP(ctx context.Context, rcpt []string, raw []byte) (err error) {
	defer func() {
		if err == nil {
			return
		}
		// The connection's deadline is the context's: when it fires first,
		// the context is about to end, and that is the error to report.
		if _, ok := ctx.Deadline(); ok && errors.Is(err, os.ErrDeadlineExceeded) {
			<-ctx.Done()
		}
		if ctx.Err() != nil {
			err = fmt.Errorf("mail: %w", ctx.Err())
		}
	}()
	host := m.smtp.Host
	addr := net.JoinHostPort(host, strconv.Itoa(m.smtp.port()))
	tlsConfig := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if m.tlsConfig != nil {
		tlsConfig = m.tlsConfig.Clone()
		tlsConfig.ServerName = host
	}
	var d net.Dialer
	var conn net.Conn
	if m.smtp.TLS == "tls" {
		conn, err = (&tls.Dialer{NetDialer: &d, Config: tlsConfig}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = d.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	defer conn.Close()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(time.Minute)
	}
	conn.SetDeadline(deadline)
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()

	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	defer c.Close()
	if err := c.Hello("localhost"); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if m.smtp.TLS == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return fmt.Errorf("mail: %s does not offer STARTTLS: set mail.smtp.tls to tls if it takes implicit TLS", addr)
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return fmt.Errorf("mail: STARTTLS: %w", err)
		}
	}
	if m.smtp.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.smtp.Username, m.password, host)); err != nil {
			return fmt.Errorf("mail: %w", err)
		}
	}
	if err := c.Mail(m.fromAddr); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	for _, r := range rcpt {
		if err := c.Rcpt(r); err != nil {
			return fmt.Errorf("mail: recipient %s: %w", r, err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if _, err := w.Write(raw); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("mail: %w", err)
	}
	return c.Quit()
}
