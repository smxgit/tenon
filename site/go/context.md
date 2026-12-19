# context.Context

A `context.Context` travels with a piece of work, such as a request,
from function to function. It carries two things: **when to stop** (a
deadline, or a cancellation), and a few **values** about the work, such
as the logged-in user.

## Stop on time

<<< @/code/examples/gofor/context/example_test.go#slow

`ctx.Done()` is a channel that closes when the work must stop: the
deadline passed, or the caller cancelled. `ctx.Err()` then says why.

<<< @/code/examples/gofor/context/example_test.go#timeout

`context.WithTimeout` gives a context that ends after 50 ms; the slow
call stops there instead of taking 2 seconds. `defer cancel()` releases
the timer when the function returns.

## The rules

- A function that can block, such as a database call or an HTTP
  request, takes a `ctx context.Context` as its first parameter.
- It passes that `ctx` on to what it calls: the whole chain stops
  together.
- `context.Background()` starts a chain, in `main` or a test; elsewhere,
  use the `ctx` you were given.

## Where Tenon uses it

- Every handler receives the request's `ctx`. When the browser goes
  away, it is cancelled, and the database calls made with it stop too.
- It carries the request's values: `security.CurrentUser(ctx)`,
  `web.IsHTMX(ctx)`, the request id in the logs.
- The `Stop(ctx)` of components gets a context that ends with the
  shutdown timeout: [The application](../guide/app).
