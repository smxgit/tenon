# Errors

A handler returns an `error` with its result. Tenon turns it into the
response: a message for the client when the error is meant for them, a
generic answer when it is not, so that an internal detail never reaches
a browser. New to Go's errors? Start with [Errors in Go](../go/errors).

## Errors for the client

<<< @/code/examples/errors/main.go#client

A `*web.Error` carries a status, a stable code and a message, sent to
the client as they are:

| Function | Status | Code |
| --- | --- | --- |
| `web.BadRequest(msg)` | 400 | `bad_request` |
| `web.Unauthorized(msg)` | 401 | `unauthorized` |
| `web.Forbidden(msg)` | 403 | `forbidden` |
| `web.NotFound(msg)` | 404 | `not_found` |
| `web.Conflict(msg)` | 409 | `conflict` |
| `web.Invalid(fields)` | 422 | `invalid` |
| `web.TooManyRequests(msg, wait)` | 429, with `Retry-After` | `too_many_requests` |
| `web.NewError(status, code, msg)` | any | yours |

`web.Invalid` takes a problem per field, as the `validate` rules give:
the form or the client shows each one next to its field. It is the way
to report what tags cannot check, such as the stock above.

<<< @/code/examples/errors/main.go#rate

## Errors of the server

Any other error, such as a database that does not answer, is a
**server error**:

<<< @/code/examples/errors/main.go#server

The client gets a 500 that says nothing about the cause:

```json
{"type":"about:blank","title":"Internal Server Error","status":500,
 "detail":"internal error","code":"internal",
 "request_id":"01a28c59-a9c4-7d9d-a6ed-21019fefb884"}
```

and the logs get the cause, with the same request id:

```json
{"level":"ERROR","msg":"request failed","method":"GET","path":"/api/report",
 "error":"monthly report: db: connection reset by peer",
 "request_id":"01a28c59-a9c4-7d9d-a6ed-21019fefb884"}
```

A message from the database or a file path tells an attacker how the
application is built; the request id is enough to find the cause in the
logs. When a failure has a message worth giving, such as "an export is
already running", `web.NewError` gives it, `WithHeader` adds a header,
and `WithCause` keeps the real error for the logs only.

## In an API and in a page

The same error answers in the request's format:

- a JSON route answers `application/problem+json` (RFC 9457), with
  `errors` by field for `web.Invalid` (see
  [JSON APIs](./json-api#errors-problem-json));
- a page answers an HTML error page, inside the layout; under htmx, the
  error page alone.

Tenon's own error page is a minimal document:

```html
<!doctype html>
<html><head><meta charset="utf-8"><title>404 Not Found</title></head><body><h1>404 Not Found</h1><p>no such order</p></body></html>
```

Inside a layout, and under htmx, only its content is written:
`<h1>404 Not Found</h1><p>no such order</p>`.

`web.ErrorView` gives yours, to a group, a controller (`a.Mount(c,
web.ErrorView(…))`) or a route. It may also return `web.Redirect`, to
send a 401 to the login page, for instance; like a handler's, the
redirect must stay on the site:

<<< @/code/examples/errors/views.templ#view

<<< @/code/examples/errors/main.go#wire

## Check an error in Go

A `*web.Error` is an ordinary Go error: `errors.As(err, &e)` finds it,
even wrapped, and `errors.Is(err, errDatabase)` sees through
`WithCause`. A test checks a handler's error without a server:

```go
_, err := getOrder(ctx, OrderID{ID: 9})
var e *web.Error
if !errors.As(err, &e) || e.Status != 404 { … }
```

## Full code

::: details main.go
<<< @/code/examples/errors/main.go
:::

::: details views.templ
<<< @/code/examples/errors/views.templ
:::
