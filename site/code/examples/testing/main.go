// Command testing is the example of the guide page "Tests".
package main

import (
	"context"
	"embed"
	"strings"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

//go:embed config
var assets embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

func wire(a *tenon.App) error {
	a.Access(web.Public())
	a.GET("/api/price", price)
	return nil
}

// #region handler
// PriceInput is the query of /api/price.
type PriceInput struct {
	Cents    int    `query:"cents" validate:"min=0"`
	Quantity int    `query:"quantity" default:"1" validate:"min=1,max=100"`
	Coupon   string `query:"coupon" validate:"max=20"`
}

// Price is the total of an order line.
type Price struct {
	TotalCents int `json:"total_cents"`
}

// price is a plain function: a test calls it like any other.
func price(ctx context.Context, in PriceInput) (Price, error) {
	total := in.Cents * in.Quantity
	switch strings.ToUpper(in.Coupon) {
	case "":
	case "TEN":
		total -= total / 10
	default:
		return Price{}, web.Invalid(map[string]string{"coupon": "unknown coupon"})
	}
	return Price{TotalCents: total}, nil
}

// #endregion handler
