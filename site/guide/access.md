# Access rules and rate limits

Every route says who may call it: anyone, a logged-in user, a role, or
a rule of your own. A route that says nothing gets the application's
default rule, and an application without one does not start. Rate
limits slow down whoever repeats a failing action.

## Rules, from the application to the route

<<< @/code/examples/access/main.go#wire

| Written | Applies to |
| --- | --- |
| `a.Access(rule)`, before the routes | every route that says nothing |
| `a.Group(prefix, rule)` | the routes of the group |
| `a.Mount(controller, rule)` | the routes of the controller |
| an option of the route | that route |

The closest one wins: `/` is public although the default is
`LoggedIn()`.

| Rule | Lets through | Otherwise |
| --- | --- | --- |
| `web.Public()` | everyone | |
| `security.LoggedIn()` | a logged-in user | 401 |
| `security.Role("admin", "staff")` | a user with one of the roles | 401 if not logged in, 403 |
| `web.Require(rule)` | what `rule` allows | what `rule` answers |

The roles are those of `security.User`, given at login (`Account.Roles`
with `security.Auth`). A rule runs before the handler and before the
input is read: a refused request costs nothing more.

For a page, a 401 shows the error page, inside the layout. To send
visitors to the login form instead, give the routes an
[error view](./errors) that answers `web.Redirect("/login")` for a 401.

## A rule of your own

A rule is a type with two methods: `Authorize`, which returns `nil` to
let the request through, and `String`, its name in route listings:

<<< @/code/examples/access/main.go#rule

`r.PathValue("id")` reads the path; `security.CurrentUser` the session.
A rule may also read a header, the time of day, or ask a database: it
receives the request's context.

## See every route's rule

`tenon routes` lists the routes as the application declares them, with
their rule:

```text
METHOD  PATTERN             ACCESS          INPUT          OUTPUT
GET     /{$}                public          -              main.Text
GET     /account            logged-in       -              main.Text
GET     /users/{id}/orders  owner-or-admin  main.UserID    main.Text
GET     /admin/stats        role=admin      -              main.Text
POST    /api/coupons/check  public          main.Coupon    main.Discount
```

A review reads it to check that no route is more open than it should
be. The Dev UI shows the same table.

## Rate limits

`security.Limiter` slows down repeated failures for a key: an account,
a client address, a coupon. It answers how long the key must wait:

<<< @/code/examples/access/main.go#limit

`security.NewLimiter(free, base, max, window)` lets `free` failures
through; from then on, each failure blocks the key for `base`, doubled
at each new failure up to `max`. A key is forgotten `window` after its
last failure. `Reset` forgets it at once, after a success.

`web.TooManyRequests(message, wait)` answers 429 with `Retry-After`,
in seconds. `web.ClientIP(ctx)` is the client's address, read from the
proxy's headers only when the proxy is in `server.trusted-proxies`;
`security.AddrKey` groups IPv6 addresses by /64, the block one
subscriber usually holds.

Logins are limited already, per account and per address: see
[Login](./authentication#what-an-attacker-learns). A limiter lives in
memory: each instance counts on its own.

## Full code

::: details main.go
<<< @/code/examples/access/main.go
:::
