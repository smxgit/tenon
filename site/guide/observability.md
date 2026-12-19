# Logs and health

## Logs

Tenon logs with Go's `log/slog`: JSON lines by default, one object per
event, ready for any log collector.

| Key | Default | |
| --- | --- | --- |
| `log.level` | `info` | `debug`, `info`, `warn` or `error` |
| `log.format` | `json` | `text` for a person reading a terminal (the `dev` profile of `tenon new` sets it) |
| `log.source` | | adds the file and line of each call |

`a.Logger()` is the application's logger. Given the request's context
(`a.Logger().InfoContext(ctx, …)` or `LogAttrs(ctx, …)`), a line gets
the request's ID, and the trace's ID when the request came with a W3C
`traceparent` header. The package-level `slog.Info` functions do not
use it: pass the logger to the code that logs.

## Errors and request IDs

Every request has an ID: the incoming `X-Request-ID` when it is 1 to 128
letters, digits, `.`, `_`, `:` or `-`, otherwise a new UUIDv7. It is
sent back in `X-Request-ID`.

<<< @/code/examples/observability/main.go#error

An error that is not a `web.Error` is a bug or an outage: the client
gets a generic answer with the request's ID, never the error's text…

```json
{"type":"about:blank","title":"Internal Server Error","status":500,"detail":"internal error","code":"internal","request_id":"req-7f3e"}
```

…and the log gets the error, with the same ID to find it:

```json
{"level":"ERROR","msg":"request failed","method":"GET","path":"/api/stock","error":"supplier: stock query: connection refused","request_id":"req-7f3e"}
```

## Health

The **management port** (`management.addr`, `localhost:9090` by
default) serves two probes, apart from the application's traffic:

| Probe | Answers | For |
| --- | --- | --- |
| `/livez` | `200 {"status":"up"}` while the process runs | restarting a process that hangs |
| `/readyz` | `200`, or `503` when a check fails or the server is shutting down | sending traffic only to instances that can serve |

A component added with `a.Add` that has a `CheckHealth(ctx) error`
method takes part in `/readyz`; the database does too.

<<< @/code/examples/observability/main.go#health

While the supplier is down, `/readyz` answers `503`, with the name of
each check but never its error, which goes to the log:

```json
{"status":"down","checks":[{"name":"supplier","status":"down"},{"name":"tls","status":"up"}]}
```

```json
{"level":"WARN","msg":"health check failed","check":"supplier","error":"supplier: connection refused"}
```

`/livez` stays `200`: restarting the application would not bring the
supplier back. Each check has 5 seconds.

## Shutdown

On `SIGTERM` (or `SIGINT`), the server stops in order:

1. `/readyz` turns red, so load balancers stop sending new requests;
2. it keeps serving for `server.shutdown.drain-delay` (`0s` by default),
   the time they take to notice;
3. it waits up to `server.shutdown.timeout` (`30s`) for the requests in
   flight, then as long again for the components to stop, in reverse
   order.

Behind a load balancer, set `drain-delay` to a few seconds, and give
the platform a grace period longer than `drain-delay` plus twice
`timeout`.

## Full code

::: details main.go
<<< @/code/examples/observability/main.go
:::
