// Command app is the example of the guide page "The application": a
// component with a lifecycle and a health check, shared with Provide and
// Need, and a module.
package main

import (
	"context"
	"errors"
	"log/slog"
	"sync"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/sse"
	"github.com/smxgit/tenon/web"
)

// #region main
func main() {
	tenon.Run(wire)
}

// wire says what the application is made of. Tenon calls it once, at
// startup, before anything is served.
func wire(a *tenon.App) error {
	catalog := &Catalog{log: a.Logger()}
	a.Add("catalog", catalog) // started before serving, stopped after
	a.Provide(catalog)        // shared with the code that needs it

	a.Install(sse.Module()) // a feature, switched on with one line
	routes(a)
	return nil
}

// #endregion main

// #region need
// routes registers the routes. It finds the catalog with Need, so it
// does not care who built it.
func routes(a *tenon.App) {
	catalog := a.Need[*Catalog]()
	hub := a.Need[*sse.Hub]() // provided by the sse module
	_ = hub

	a.GET("/products", func(ctx context.Context, _ web.NoInput) ([]string, error) {
		return catalog.Products(), nil
	}, web.Public())
}

// #endregion need

// #region component
// Catalog is a component: Tenon calls Start before the application serves
// requests, and Stop when it shuts down.
type Catalog struct {
	log      *slog.Logger
	mu       sync.Mutex
	products []string
}

// Start loads the products.
func (c *Catalog) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.products = []string{"tea", "coffee"}
	c.log.Info("catalog loaded", "products", len(c.products))
	return nil
}

// Stop runs at shutdown, after the last request.
func (c *Catalog) Stop(ctx context.Context) error {
	c.log.Info("catalog closed")
	return nil
}

// #endregion component

// #region health
// CheckHealth takes part in /readyz: while it returns an error, the
// application says it is not ready, and a load balancer sends it nothing.
func (c *Catalog) CheckHealth(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.products) == 0 {
		return errors.New("the catalog is empty")
	}
	return nil
}

// #endregion health

// Products returns the products.
func (c *Catalog) Products() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.products
}

// clear empties the catalog, for the test of /readyz.
func (c *Catalog) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.products = nil
}
