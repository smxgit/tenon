// Command errors is the example of the guide page "Errors".
package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// Order is an order of the shop.
type Order struct {
	ID       int64 `json:"id"`
	Paid     bool  `json:"paid"`
	Quantity int   `json:"quantity"`
}

// OrderID is the {id} of the path.
type OrderID struct {
	ID int64 `path:"id"`
}

// NewOrder is the body of POST /api/orders.
type NewOrder struct {
	Product  string `json:"product" validate:"required"`
	Quantity int    `json:"quantity" validate:"min=1"`
}

// orders is the shop's orders; mu guards it, as handlers run at the
// same time.
var (
	mu     sync.Mutex
	orders = map[int64]Order{1: {ID: 1, Paid: true, Quantity: 2}, 2: {ID: 2, Quantity: 1}}
)

// errDatabase stands for a failure of the database.
var errDatabase = errors.New("db: connection reset by peer")

// #region client
// getOrder answers 404 when the order does not exist.
func getOrder(ctx context.Context, in OrderID) (Order, error) {
	mu.Lock()
	defer mu.Unlock()
	o, ok := orders[in.ID]
	if !ok {
		return Order{}, web.NotFound("no such order")
	}
	return o, nil
}

// createOrder checks what tags cannot: the stock.
func createOrder(ctx context.Context, in NewOrder) (web.Created[Order], error) {
	if in.Quantity > 5 {
		return web.Created[Order]{}, web.Invalid(map[string]string{
			"quantity": "only 5 left in stock",
		})
	}
	return web.Created[Order]{Value: Order{ID: 3, Quantity: in.Quantity}}, nil
}

// payOrder answers 409 when the order is already paid.
func payOrder(ctx context.Context, in OrderID) (Order, error) {
	mu.Lock()
	defer mu.Unlock()
	o, ok := orders[in.ID]
	switch {
	case !ok:
		return Order{}, web.NotFound("no such order")
	case o.Paid:
		return Order{}, web.Conflict("the order is already paid")
	}
	o.Paid = true
	orders[in.ID] = o // o is a copy: store it back
	return o, nil
}

// #endregion client

// #region server
// report fails: the database does not answer. The client gets a generic
// 500; the logs get the cause, with the request id.
func report(ctx context.Context, _ web.NoInput) ([]Order, error) {
	return nil, fmt.Errorf("monthly report: %w", errDatabase)
}

// export is busy: the client gets 503 with its own message, and the logs
// the cause.
func export(ctx context.Context, _ web.NoInput) ([]Order, error) {
	return nil, web.NewError(503, "export_busy", "an export is already running, try again in a minute").
		WithHeader("Retry-After", "60").
		WithCause(errDatabase)
}

// #endregion server

// #region rate
// search is limited: too many requests get 429 and Retry-After.
func search(ctx context.Context, _ web.NoInput) ([]Order, error) {
	return nil, web.TooManyRequests("slow down", 30*time.Second)
}

// #endregion rate

// orderPage answers the HTML page of an order.
func showOrder(ctx context.Context, in OrderID) (web.View, error) {
	mu.Lock()
	defer mu.Unlock()
	o, ok := orders[in.ID]
	if !ok {
		return nil, web.NotFound("no such order")
	}
	return orderPage(o), nil
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())
	a.GET("/api/orders/{id}", getOrder)
	a.POST("/api/orders", createOrder)
	a.POST("/api/orders/{id}/pay", payOrder)
	a.GET("/api/report", report)
	a.GET("/api/export", export)
	a.GET("/api/search", search)

	shop := a.Group("/", web.ErrorView(func(e *web.Error) web.View { return errorPage(e) }))
	shop.GET("/orders/{id}", showOrder)
	a.GET("/plain/orders/{id}", showOrder) // Tenon's default error page
	return nil
}

// #endregion wire
