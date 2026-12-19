// Command mail is the example of the guide page "Mail".
package main

import (
	"context"
	"embed"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/mail"
	"github.com/smxgit/tenon/web"
)

//go:embed config
var assets embed.FS

//go:embed mail
var mailFiles embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())
	a.Install(mail.Module(mailFiles)) // the templates of mail/
	shop := &Shop{mailer: a.Need[*mail.Mailer]()}
	a.POST("/orders", shop.Order)
	a.POST("/contact", shop.Contact)
	return nil
}

// #endregion wire

// Shop sends the shop's e-mail.
type Shop struct {
	mailer *mail.Mailer
}

// OrderInput is the body of POST /orders.
type OrderInput struct {
	Name   string `json:"name" validate:"required,max=100"`
	Email  string `json:"email" validate:"required,email"`
	Number string `json:"number" validate:"required,max=20"`
}

// #region send
// Order confirms an order by e-mail, with the template mail/order.html.
func (s *Shop) Order(ctx context.Context, in OrderInput) (web.NoContent, error) {
	// In an application, the address comes from the order row, never
	// from the request: a public route must not mail anyone it is told to.
	err := s.mailer.Send(ctx, mail.Message{
		To:       []string{in.Email},
		Template: "order",
		Data: map[string]string{
			"Name":   in.Name,
			"Number": in.Number,
			"URL":    "https://shop.example.com/orders/" + in.Number,
		},
	})
	return web.NoContent{}, err
}

// #endregion send

// ContactInput is the body of POST /contact.
type ContactInput struct {
	Email   string `json:"email" validate:"required,email"`
	Message string `json:"message" validate:"required,max=2000"`
}

// #region plain
// Contact forwards a visitor's message to the shop, without a template;
// a reply goes to the visitor.
func (s *Shop) Contact(ctx context.Context, in ContactInput) (web.NoContent, error) {
	err := s.mailer.Send(ctx, mail.Message{
		To:      []string{"team@example.com"},
		ReplyTo: in.Email,
		Subject: "A message from the website",
		Text:    in.Message,
	})
	return web.NoContent{}, err
}

// #endregion plain
