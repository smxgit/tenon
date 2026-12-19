# Middleware

A **middleware** does something around the handlers: it adds a header,
measures the time, checks a condition, before or after the handler
runs. In Tenon a middleware is Go's ordinary one, a function that takes
the next handler and returns a handler, so the middlewares written for
`net/http` work as they are.

## Write one

<<< @/code/examples/middleware/main.go#write

The middleware does its work, then calls `next.ServeHTTP(w, r)` to
hand the request on; code after that call runs once the handler has
answered. A middleware that answers itself, such as a refusal, does not
call `next`.

## Where it applies

<<< @/code/examples/middleware/main.go#wire

| Declared with | Wraps |
| --- | --- |
| `a.Use(mw)` | every request, the 404s included |
| `a.Group(prefix, web.Middleware(mw))` | the group's routes |
| an option of a route, `a.GET(path, h, mw)` | that route |

A plain `func(http.Handler) http.Handler` becomes a route or group
option with `web.Middleware(mw)`; a function that already returns a
`web.Middleware`, such as `trace` below, is one.

## The order

<<< @/code/examples/middleware/main.go#trace

A request to `/admin/stats` gets `X-Trace: app, admin, route`: the
middlewares of `a.Use` run first, then the group's, then the route's,
each in the order given, and the handler last. On the way back, after
`next.ServeHTTP`, the order is reversed.

The middlewares of a group or a route run before its access rule: a
middleware that counts requests also counts those the rule refuses.

## HTTP cache

Two middlewares of Tenon set a route's or a group's cache:

- `web.CacheControl("max-age=60")` lets browsers and proxies keep the
  answers a minute; errors keep `no-store`;
- `web.ETag()` adds an `ETag`, a fingerprint of the body: the browser
  sends it back in `If-None-Match`, and gets `304 Not Modified`, without
  a body, while the answer has not changed. An htmx fragment polled
  every few seconds then costs an empty answer.

`web.ETag()` leaves alone the answers that set a cookie, that stream, or
that are larger than 1 MiB; without `CacheControl`, it sets `no-cache`
so the browser asks each time.

## Already in place

Tenon installs its own middlewares before yours, configured by
`config/application.yaml`: the request id, the security headers (CSP,
HSTS…), the protection against cross-site requests, sessions, and
compression. Their keys are in the
[configuration reference](../reference/configuration).

## Full code

::: details main.go
<<< @/code/examples/middleware/main.go
:::
