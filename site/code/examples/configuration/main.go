// Command configuration is the example of the guide page
// "Configuration": a section of the configuration bound to a struct.
package main

import (
	"context"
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

// #region struct
// ShopConfig is the "shop" section of the configuration.
type ShopConfig struct {
	Name      string `validate:"required"`
	Greeting  string `default:"Welcome"`
	PublicURL string `cfg:"public-url"`
	// PageSize has a default: the files need not set it.
	PageSize int `cfg:"page-size" default:"20"`
	// APIKey is required, and secret: it never shows in logs or output.
	APIKey config.Secret[string] `cfg:"api-key" validate:"required"`
}

// #endregion struct

// #region bind
func wire(a *tenon.App) error {
	shop := config.Bind[ShopConfig](a.Config(), "shop")
	a.Logger().Info("shop", "name", shop.Name, "api_key", shop.APIKey)

	a.GET("/about", func(ctx context.Context, _ web.NoInput) (ShopConfig, error) {
		return shop, nil
	}, web.Public())
	return nil
}

// #endregion bind

// pay would call the payment provider with the key itself.
func pay(shop ShopConfig) string {
	// #region value
	key := shop.APIKey.Value() // the string itself, for the provider's client
	// #endregion value
	return key
}
