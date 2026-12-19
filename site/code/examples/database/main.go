// Command database is the example of the guide page "The database".
package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"sync"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/starters/sqlite"
	"github.com/smxgit/tenon/web"
)

//go:embed config
var assets embed.FS

//go:embed migrations
var migrations embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())
	db := a.Database(sqlite.Driver()) // opens datasource.url; checked by /readyz
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	a.Migrations(sub)
	a.Mount(&Shop{db: db, products: NewProductRepo(db), orders: NewOrderRepo(db)})
	return nil
}

// #endregion wire

// Shop is the shop's API.
//
//tenon:controller /api
type Shop struct {
	db       *data.DB
	products ProductRepo
	orders   OrderRepo

	mu       sync.Mutex
	receipts []int64 // orders whose receipt was sent
}

// NewProduct is the body of POST /api/products.
type NewProduct struct {
	Name       string `json:"name" validate:"required,max=100"`
	PriceCents int    `json:"price_cents" validate:"min=0"`
	Stock      int    `json:"stock" validate:"min=0"`
}

// #region crud
// Create adds a product: Insert sets its ID, version and dates.
//
//tenon:post /products
func (s *Shop) Create(ctx context.Context, in NewProduct) (Product, error) {
	p := Product{Name: in.Name, PriceCents: in.PriceCents, Stock: in.Stock}
	err := s.products.Insert(ctx, &p)
	return p, err
}

// PriceChange is the body of PUT /api/products/{id}/price: the version
// read with the product comes back with the change.
type PriceChange struct {
	ID         int64 `path:"id"`
	PriceCents int   `json:"price_cents" validate:"min=0"`
	Version    int64 `json:"version"`
}

// SetPrice changes a price, unless someone changed the product since the
// caller read it.
//
//tenon:put /products/{id}/price
func (s *Shop) SetPrice(ctx context.Context, in PriceChange) (Product, error) {
	p, err := s.products.FindByID(ctx, in.ID)
	if errors.Is(err, data.ErrNotFound) {
		return Product{}, web.NotFound("no such product")
	}
	if err != nil {
		return Product{}, err
	}
	p.PriceCents, p.Version = in.PriceCents, in.Version
	err = s.products.Update(ctx, &p)
	if errors.Is(err, data.ErrConflict) {
		return Product{}, web.Conflict("the product changed since you read it; read it again")
	}
	return p, err
}

// #endregion crud

// Below is the ?max= of GET /api/products/cheap.
type Below struct {
	Max int `query:"max" default:"1000"`
}

// Cheap lists the products under a price.
//
//tenon:get /products/cheap
func (s *Shop) Cheap(ctx context.Context, in Below) ([]Product, error) {
	return s.products.FindByPriceCentsLessThanOrderByPriceCents(ctx, in.Max)
}

// #region page
// PageInput is ?page= and ?size=.
type PageInput struct {
	Page int `query:"page" validate:"min=0"`
	Size int `query:"size" default:"20" validate:"min=1,max=100"`
}

// InStock lists the products in stock, one page at a time.
//
//tenon:get /products/in-stock
func (s *Shop) InStock(ctx context.Context, in PageInput) (data.Slice[Product], error) {
	return s.products.FindByStockGreaterThanOrderByName(ctx, 0, data.Page{Number: in.Page, Size: in.Size})
}

// #endregion page

// Pattern is the ?q= of GET /api/products/search.
type Pattern struct {
	Q string `query:"q" validate:"required,max=50"`
}

// Search finds products by a part of their name.
//
//tenon:get /products/search
func (s *Shop) Search(ctx context.Context, in Pattern) ([]Product, error) {
	return s.products.Search(ctx, data.Like("%", in.Q, "%"))
}

// #region sql
// Stats is a summary of the shop.
type Stats struct {
	SoldOut      int64 `json:"sold_out"`
	StockValue   int64 `json:"stock_value_cents"`
	ReceiptsSent int   `json:"receipts_sent"`
}

// Stats counts with a derived query, and sums with SQL written by hand.
//
//tenon:get /stats
func (s *Shop) Stats(ctx context.Context, _ web.NoInput) (Stats, error) {
	soldOut, err := s.products.CountByStock(ctx, 0)
	if err != nil {
		return Stats{}, err
	}
	var value int64
	err = s.db.QueryRow(ctx, "SELECT coalesce(sum(price_cents * stock), 0) FROM products").Scan(&value)
	if err != nil {
		return Stats{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{SoldOut: soldOut, StockValue: value, ReceiptsSent: len(s.receipts)}, nil
}

// #endregion sql

// Purchase is the body of POST /api/orders.
type Purchase struct {
	ProductID int64 `json:"product_id"`
	Quantity  int   `json:"quantity" validate:"min=1"`
}

// #region tx
// Buy takes the quantity from the stock and records the order, both or
// neither: an error inside Tx rolls back what it did.
//
//tenon:post /orders
func (s *Shop) Buy(ctx context.Context, in Purchase) (Order, error) {
	var o Order
	err := s.db.Tx(ctx, func(ctx context.Context) error {
		p, err := s.products.FindByID(ctx, in.ProductID)
		if errors.Is(err, data.ErrNotFound) {
			return web.NotFound("no such product")
		}
		if err != nil {
			return err
		}
		o = Order{ProductID: p.ID, Quantity: in.Quantity}
		if err := s.orders.Insert(ctx, &o); err != nil {
			return err
		}
		if p.Stock < in.Quantity { // checked after the insert, to show the rollback
			return web.Conflict("not enough stock")
		}
		p.Stock -= in.Quantity
		err = s.products.Update(ctx, &p)
		if errors.Is(err, data.ErrConflict) { // another order changed it meanwhile
			return web.Conflict("the stock changed; try again")
		}
		if err != nil {
			return err
		}
		s.db.AfterCommit(ctx, func() { s.sendReceipt(o.ID) }) // only once it is saved
		return nil
	})
	return o, err
}

// #endregion tx

// sendReceipt stands for an email: something outside the database, done
// only once the order is committed.
func (s *Shop) sendReceipt(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.receipts = append(s.receipts, id)
}

// Count is a number of rows.
type Count struct {
	N int64 `json:"n"`
}

// OrderCount counts the orders.
//
//tenon:get /orders/count
func (s *Shop) OrderCount(ctx context.Context, _ web.NoInput) (Count, error) {
	n, err := s.orders.Count(ctx)
	return Count{n}, err
}
