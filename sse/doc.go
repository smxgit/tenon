// Package sse pushes updates to the pages people have open, with
// Server-Sent Events and htmx's hx-sse extension.
//
//	a.Install(sse.Module())
//	hub := a.Need[*sse.Hub]()
//
// A stream route is a page route with its own access rule; its handler
// chooses the topics, never the browser:
//
//	a.GET("/events", func(ctx context.Context, _ web.NoInput) (web.View, error) {
//		u, _ := security.CurrentUser(ctx)
//		return hub.Subscribe(ctx, "orders", sse.Topic("user", u.ID))
//	}, security.LoggedIn())
//
// Any code then publishes: a signal, on which a page reloads a part with
// its own user's rights (hx-trigger="orders-changed from:body"), or an
// HTML fragment that htmx swaps into the connecting element's target:
//
//	hub.Publish(ctx, "orders", sse.Signal("orders-changed"))
//	hub.Publish(ctx, sse.Topic("user", id), sse.HTML(views.Notice(n)))
//
// The page connects with <div hx-sse:connect="/events">; web.Head links
// the extension once the module is installed.
package sse
