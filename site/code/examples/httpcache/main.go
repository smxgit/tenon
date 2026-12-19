// Command httpcache is the example of the guide page "Compression and
// HTTP cache".
package main

import (
	"context"
	"embed"
	"fmt"
	"slices"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

//go:embed static
var assets embed.FS // static/ is served under /static, fingerprinted

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())

	// Anyone may keep the catalog a minute, browsers and shared caches.
	a.GET("/api/catalog", catalog, web.CacheControl("public, max-age=60"))

	// The stock is checked each time, but costs nothing while it is the same.
	a.GET("/api/stock", stock, web.ETag())

	// The search term, chosen by the visitor, next to the account's data:
	// never compressed (BREACH).
	a.GET("/api/search", search, web.NoCompression())
	return nil
}

// #endregion wire

// Product is an item of the catalog.
type Product struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// catalog is long enough to be worth compressing.
func catalog(ctx context.Context, _ web.NoInput) ([]Product, error) {
	var ps []Product
	for i := range 100 {
		ps = append(ps, Product{ID: i + 1, Name: fmt.Sprintf("Tea number %d", i+1)})
	}
	return ps, nil
}

// Stock is the stock of the shop.
type Stock struct {
	Teapots int `json:"teapots"`
}

func stock(ctx context.Context, _ web.NoInput) (Stock, error) {
	return Stock{Teapots: 3}, nil
}

// SearchInput is the query of /api/search.
type SearchInput struct {
	Q string `query:"q" validate:"max=100"`
}

// Results echo the search term next to the account's data.
type Results struct {
	Query   string   `json:"query"`
	Account string   `json:"account"`
	Orders  []string `json:"orders"`
}

func search(ctx context.Context, in SearchInput) (Results, error) {
	return Results{Query: in.Q, Account: "acct_7f3e…", Orders: slices.Repeat([]string{"A-1042"}, 200)}, nil
}
