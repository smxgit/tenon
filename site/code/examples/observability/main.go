// Command observability is the example of the guide page "Logs and
// health".
package main

import (
	"context"
	"errors"
	"sync/atomic"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region health
// Supplier is the connection to a supplier's stock service. It reports
// its health, so /readyz turns red when the service cannot be reached.
type Supplier struct {
	down atomic.Bool
}

// CheckHealth makes Supplier an observe.HealthChecker.
func (s *Supplier) CheckHealth(ctx context.Context) error {
	if s.down.Load() {
		return errors.New("supplier: connection refused")
	}
	return nil
}

func wire(a *tenon.App) error {
	a.Access(web.Public())
	supplier := &Supplier{}
	a.Add("supplier", supplier) // started, stopped and checked with the app
	a.GET("/api/stock", supplier.Stock)
	return wireDemo(a, supplier)
}

// #endregion health

// Stock is the stock of the shop.
type Stock struct {
	Teapots int `json:"teapots"`
}

// #region error
// Stock fails like code does: the client gets a generic 500, the log
// gets the error with the request's ID.
func (s *Supplier) Stock(ctx context.Context, _ web.NoInput) (Stock, error) {
	if s.down.Load() {
		return Stock{}, errors.New("supplier: stock query: connection refused")
	}
	return Stock{Teapots: 3}, nil
}

// #endregion error

// wireDemo lets the tests take the supplier down; never in an application.
func wireDemo(a *tenon.App, s *Supplier) error {
	a.POST("/demo/supplier-down", func(ctx context.Context, _ web.NoInput) (web.NoContent, error) {
		s.down.Store(true)
		return web.NoContent{}, nil
	})
	return nil
}
