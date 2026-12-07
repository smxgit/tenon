package mail_test

import (
	"context"

	"github.com/smxgit/tenon/mail"
)

// Send a message from the template mail/welcome.html, with its data. The
// mailer comes from the wiring function: a.Need[*mail.Mailer]().
func ExampleMailer_Send() {
	var mailer *mail.Mailer // a.Need[*mail.Mailer]()
	err := mailer.Send(context.Background(), mail.Message{
		To:       []string{"zoe@example.com"},
		Template: "welcome",
		Data:     map[string]any{"Name": "Zoë", "URL": "https://example.com/confirm"},
	})
	if err != nil {
		// handle the error: the message was not sent
	}
}
