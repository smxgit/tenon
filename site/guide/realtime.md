# Realtime

The `sse` module pushes updates to the pages people have open: an order
is ready, and the customer's page shows it without a reload. It uses
Server-Sent Events, a stream the browser keeps open, and htmx's SSE
extension: no WebSocket, no JavaScript to write.

## Install

<<< @/code/examples/realtime/main.go#wire

With the module installed, `web.Head()` in the layout also links
htmx's SSE extension.

## The stream route

A page opens one stream, from a route of yours:

<<< @/code/examples/realtime/main.go#stream

The handler subscribes the request to **topics**, names such as
`orders`; `sse.Topic("user", u.ID)` builds one from parts. The handler
chooses them, never the browser, so a visitor cannot listen to someone
else's topic. The route has its access rule like any other: here,
`LoggedIn()`, and a visitor who is not logged in gets a 401.

## Publish

Any code publishes to a topic, and every stream subscribed to it
receives the event:

<<< @/code/examples/realtime/main.go#publish

There are two kinds of events:

| Event | The page | Use it for |
| --- | --- | --- |
| `sse.Signal("orders-changed")` | fires a DOM event of that name | telling pages that something changed; each page reloads its part, with its own user's rights |
| `sse.HTML(view)` | swaps the HTML into the connecting element's target | a fragment meant for one user's topic |

A signal carries no data: every page that gets it asks the server again,
through its normal routes and access rules. Prefer it for anything
shared, and send HTML only to a topic that belongs to one user.

## The page

<<< @/code/examples/realtime/views.templ#page

`hx-sse:connect` opens the stream. Unnamed events (HTML) go to the
element's `hx-target`, with its `hx-swap`. Named events (signals)
trigger `hx-trigger="orders-changed from:body"`.

The list also reloads on `htmx:sse:after:connection`, which fires each
time the stream opens: at page load, and when the browser reconnects
after `sse.max-age` or a dropped network. Events published while it was
disconnected are not replayed, so this reload is what keeps the list
right.

<<< @/code/examples/realtime/views.templ#notice

## Streams in production

| Key | Default | |
| --- | --- | --- |
| `sse.keep-alive` | `15s` | a comment sent on an idle stream, so proxies do not close it |
| `sse.max-age` | `5m` | the stream closes and the browser reconnects at once, through the access rule again: a logout or a revoked role stops the events |
| `sse.max-streams` | `10000` | above, a new stream gets a 503 |

A hub delivers to the streams of its own instance. With several
instances, `tenon add sse-relay` adds `sse.Relay(db)`: `Publish` then
writes the event to the database, in the transaction of its context if
there is one (delivered once it commits), and every instance delivers
it to its streams. Events are not replayed: a page that reconnects gets
the events published from then on, hence the reload on
`htmx:sse:after:connection` above.

Without a relay, `Publish` sends at once, even inside a transaction that
later rolls back. Publish after the commit instead:

```go
db.AfterCommit(ctx, func() { hub.Publish(ctx, "orders", sse.Signal("orders-changed")) })
```

## Full code

::: details main.go
<<< @/code/examples/realtime/main.go
:::

::: details views.templ
<<< @/code/examples/realtime/views.templ
:::
