// Command production is the example of the guide pages "TLS and
// certificates" and "Configuration and secrets".
package main

import (
	"context"
	"crypto/subtle"
	"embed"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/web"
)

//go:embed config
var assets embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// #region config
// ShopConfig is the shop section of the configuration.
type ShopConfig struct {
	Currency string `cfg:"currency" default:"EUR"`
	// WebhookKey is a secret: printed and logged as ******.
	WebhookKey config.Secret[string] `cfg:"webhook-key" validate:"required"`
}

func wire(a *tenon.App) error {
	c := config.Bind[ShopConfig](a.Config(), "shop")
	a.Logger().Info("shop configured", "shop", c) // the key shows as ******
	a.POST("/webhooks/payment", (&Webhooks{key: c.WebhookKey}).Payment, web.Public())
	return nil
}

// #endregion config

// Webhooks receives the payment provider's calls.
type Webhooks struct {
	key config.Secret[string]
}

// PaymentInput is a call: the provider proves it knows the key.
type PaymentInput struct {
	Key string `header:"X-Webhook-Key" validate:"max=200"`
}

// Payment accepts a call that carries the key.
func (w *Webhooks) Payment(ctx context.Context, in PaymentInput) (web.NoContent, error) {
	if subtle.ConstantTimeCompare([]byte(in.Key), []byte(w.key.Value())) != 1 {
		return web.NoContent{}, web.Unauthorized("wrong key")
	}
	return web.NoContent{}, nil
}
