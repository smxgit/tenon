// Command realtime is the example of the guide page "Realtime".
package main

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/sse"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(security.LoggedIn())
	a.Layout(layout)
	a.Install(sse.Module()) // the hub; web.Head links htmx's SSE extension
	hub := a.Need[*sse.Hub]()
	shop := &Shop{hub: hub}

	a.Page("/orders", ordersPage())
	a.GET("/orders/list", shop.List)
	a.GET("/events", shop.Events)
	a.POST("/orders/{id}/ready", shop.Ready, security.Role("staff"))
	return wireDemo(a)
}

// #endregion wire

// Shop tells its customers when their orders are ready.
type Shop struct {
	hub   *sse.Hub
	mu    sync.Mutex
	ready []int64
}

// List is the list of ready orders, the fragment the page reloads.
func (s *Shop) List(ctx context.Context, _ web.NoInput) (web.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return orderList(slices.Clone(s.ready)), nil
}

// #region stream
// Events is the stream of the logged-in user: the orders of everyone,
// and the notices meant for this user. The handler chooses the topics;
// the browser cannot ask for someone else's.
func (s *Shop) Events(ctx context.Context, _ web.NoInput) (web.View, error) {
	u, _ := security.CurrentUser(ctx)
	return s.hub.Subscribe(ctx, "orders", sse.Topic("user", u.ID))
}

// #endregion stream

// Ready is the body of POST /orders/{id}/ready.
type Ready struct {
	ID       int64  `path:"id"`
	Customer string `json:"customer" validate:"required"`
}

// #region publish
// Ready marks an order ready: every open list reloads, and its customer
// gets a notice.
func (s *Shop) Ready(ctx context.Context, in Ready) (web.NoContent, error) {
	s.mu.Lock()
	s.ready = append(s.ready, in.ID)
	s.mu.Unlock()
	if err := s.hub.Publish(ctx, "orders", sse.Signal("orders-changed")); err != nil {
		return web.NoContent{}, err
	}
	msg := fmt.Sprintf("Your order %d is ready", in.ID)
	return web.NoContent{}, s.hub.Publish(ctx, sse.Topic("user", in.Customer), sse.HTML(notice(msg)))
}

// #endregion publish

// wireDemo adds a login for anyone, for the example's tests only.
func wireDemo(a *tenon.App) error {
	a.POST("/demo-login", func(ctx context.Context, in DemoUser) (web.NoContent, error) {
		var roles []string
		if in.Staff {
			roles = []string{"staff"}
		}
		return web.NoContent{}, security.SetUser(ctx, security.User{ID: in.ID, Roles: roles})
	}, web.Public()) // never in an application
	return nil
}

// DemoUser is the body of POST /demo-login.
type DemoUser struct {
	ID    string `json:"id" validate:"required"`
	Staff bool   `json:"staff"`
}
