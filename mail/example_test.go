package mail_test

import (
	"context"
	"log"

	"github.com/smxgit/tenon/mail"
)

// Send a message from the template mail/welcome.html, with its data. The
// mailer comes from the wiring function: a.Need[*mail.Mailer]().
func ExampleMailer_Send() {
	var mailer *mail.Mailer // a.Need[*mail.Mailer]()
	data := map[string]any{"Name": "Zoë", "ConfirmURL": "https://example.com/confirm"}
	err := mailer.Send(context.Background(), mail.Message{To: []string{"zoe@example.com"}, Template: "welcome", Data: data})
	if err != nil {
		log.Printf("welcome e-mail: %v", err)
	}
}
