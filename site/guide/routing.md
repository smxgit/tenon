# Routing and handlers

A **route** joins a method and a path, such as `GET /notes/{id}`, to the
function that answers it, the **handler**. In Tenon, a handler is a
plain Go function: it receives a struct with what the request carries,
and returns a result and an error. Tenon reads the request into the
struct, and writes the result as HTML or JSON.

## Declare routes

<<< @/code/examples/routing/main.go#wire

Each route is declared with its full path, in `main`'s wiring function,
so the list of the application's addresses is in one place. `tenon
routes` prints it: each route's method, path, access rule, input and
output.

`{id}` in a path is a **wildcard**: it matches one segment, such as
`/notes/42`. The patterns are those of Go's `net/http`: `{path...}`
matches the rest of the path, and `/notes/{$}` matches `/notes/` alone.

## The handler

<<< @/code/examples/routing/main.go#handlers

A handler is a function `func(ctx context.Context, in In) (Out, error)`:

- `ctx` carries the request's context: its deadline, the logged-in
  user, the request id for the logs;
- `in` is the input, read from the request;
- `Out` is the result: a `web.View` answers HTML, any other type is sent
  as JSON;
- the `error` decides the error response: `web.NotFound("no such note")`
  answers 404 with that message (see [Errors](./errors)).

A handler is written and tested like any function: no
`http.ResponseWriter` to fill, no request to parse.

## Inputs

The input is a struct whose tags (see [Struct tags](../go/struct-tags))
say where each field comes from:

<<< @/code/examples/routing/main.go#inputs

| Tag | Reads |
| --- | --- |
| `path:"id"` | the `{id}` wildcard of the path |
| `query:"q"` | the query string: `?q=tea` |
| `form:"text"` | a field of a submitted form |
| `header:"X-Name"` | a request header |
| `cookie:"name"` | a cookie |
| `file:"cover"` | an uploaded file (`web.Upload`) |
| no tag | the JSON body, with the field's `json` name |

`default:"1"` gives the value when the request has none, and `validate`
checks it:

| Rule | Checks |
| --- | --- |
| `required` | the value is present and not empty |
| `min=1`, `max=200` | a number's bounds, or a text's or a list's length |
| `len=5` | a text's exact length, in characters |
| `email` | an email address |
| `oneof=draft published` | one of these values |
| `trim` | removes the spaces around a text first |

`tenon generate`, which `tenon dev` runs for you on each save, reads
these tags and writes the code that reads and checks the input in
`zz_tenon_gen.go`, a file to commit and not to edit. No reflection runs
on a request: the generated code is plain Go you can read.

When the request does not fit, the handler is not called:

| Request | Answer |
| --- | --- |
| `/notes/abc` (`{id}` is a number) | 404: no such address |
| `/notes?page=two` | 422, field `page`: "must be an integer" |
| `/notes?page=0` | 422, field `page`: "at least 1" |
| `DELETE /notes/1` | 405, with the `Allow` header listing `GET` |

A route without input takes `web.NoInput`.

## Controllers

When several routes share their data, a **controller** groups them: a
type whose methods are handlers, each with its route in a comment:

<<< @/code/examples/routing/main.go#controller

`//tenon:controller /admin` gives the prefix of its routes, and
`//tenon:get /stats` makes `Stats` answer `GET /admin/stats`. `tenon
generate` writes the controller's `Routes` method, which `a.Mount`
calls. Options given to `Mount`, here an access rule, apply to all its
routes; `//tenon:get /path public` makes one route public.

## Groups

`a.Group("/api/v1")` returns a group: its routes share the prefix, and
the options given to the group, such as an access rule or a middleware.
Most applications need few groups: a route with its full path is easier
to find.

## Access rules

Every route says who may call it. Tenon refuses to start when one does
not:

```text
wiring: web: route GET /notes declares no access rule: add web.Public() or web.Require(rule)
```

`a.Access`, called before the routes, sets the rule of the routes that
say nothing, and a route, a group or a controller can say otherwise. `web.Public()` lets everyone
through; `web.Require(rule)` runs the rule before the handler:

<<< @/code/examples/routing/main.go#rule

Here a request without the key gets 403 "admins only". Accounts bring
their own rules: `security.LoggedIn()` and `security.Role("admin")`
(see the [tutorial's accounts](../tutorial/07-accounts)).

## Full code

::: details main.go
<<< @/code/examples/routing/main.go
:::
