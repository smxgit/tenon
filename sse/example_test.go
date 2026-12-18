package sse_test

import (
	"context"
	"log"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/sse"
	"github.com/smxgit/tenon/web"
)

// A stream route chooses its topics after its access check, and a handler
// publishes once its transaction commits. The page connects with
// <div hx-sse:connect="/events"></div> and reloads its list with
// hx-trigger="orders-changed from:body". The hub comes from the wiring
// function: a.Need[*sse.Hub]() after a.Install(sse.Module()), and events
// is registered with a.GET("/events", events, security.LoggedIn()).
func ExampleHub_Publish() {
	var hub *sse.Hub
	var db *data.DB
	if hub == nil {
		return
	}
	events := func(ctx context.Context, _ web.NoInput) (web.View, error) {
		u, _ := security.CurrentUser(ctx)
		return hub.Subscribe(ctx, "orders", sse.Topic("user", u.ID))
	}
	_ = events

	ctx := context.Background()
	db.AfterCommit(ctx, func() {
		if err := hub.Publish(ctx, "orders", sse.Signal("orders-changed")); err != nil {
			log.Print(err)
		}
	})
}

// With several instances, the relay carries each event to all of them,
// through the application's database; Publish is unchanged, and an event
// published inside a transaction is sent once it commits. The migration
// that tenon add sse-relay creates holds the table.
func ExampleRelay() {
	var a *tenon.App
	var db *data.DB
	if a == nil {
		return
	}
	a.Install(sse.Module())
	a.Install(sse.Relay(db))
	hub := a.Need[*sse.Hub]()

	ctx := context.Background()
	err := db.Tx(ctx, func(ctx context.Context) error {
		// ... the order is saved with ctx ...
		return hub.Publish(ctx, "orders", sse.Signal("orders-changed"))
	})
	if err != nil {
		log.Print(err)
	}
}
