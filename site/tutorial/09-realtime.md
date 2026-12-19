# 9. Realtime: other people see a new book appear

When someone adds a book, the others see it only when they reload the
page. We make the shelf live: each open page keeps a connection to the
server, which tells it when the shelf changes, and the page reloads its
list on its own.

## Add the realtime module

```sh
go tool tenon add sse
```

It adds to `main.go` the line `a.Install(sse.Module())`, and to
`config/application.yaml` its keys, commented. The module uses
[Server-Sent Events](https://developer.mozilla.org/docs/Web/API/Server-sent_events):
a request that stays open, on which the server sends messages.
`web.Head()` now also loads htmx's `hx-sse` extension.

## A stream, and a signal

In `pages.go`, `BookPages` gains the module's **hub**, which keeps the
open streams:

<<< @/code/tutorial/step09/pages.go#controller

At the end of the file, three additions:

<<< @/code/tutorial/step09/pages.go#live

- `Events` opens the stream of the topic `"books"`. Like every route, it
  needs an account; the handler chooses the topic, never the browser.
- `Books` answers the list alone, for a page that reloads it.
- `changed` publishes the signal `books-changed` on the topic.

`List` wraps the page in the connection:

<<< @/code/tutorial/step09/pages.go#list

`Create` and `Delete` call `p.changed(ctx)` once the shelf has changed:

<<< @/code/tutorial/step09/pages.go#form

<<< @/code/tutorial/step09/pages.go#delete

::: info Why a signal, and not the new book?
The server could send the book's HTML itself. But the list differs from
one person to another: only the person who added a book sees its
**Delete** button. With a signal, each page asks for its list again,
with its own account's rights.
:::

## The page listens

In `views.templ`, the list moves to a component of its own, `bookItems`,
which reloads itself when the signal arrives, and `live` opens the
connection:

<<< @/code/tutorial/step09/views.templ#list

`hx-sse:connect="/events"` opens the stream; each event it receives
becomes a DOM event of the same name. `hx-trigger="books-changed
from:body"` then asks `/books/list` again, and `hx-swap="outerHTML"`
puts the answer in place of the list. The form is not part of it: what
someone is typing stays.

## Wire it

In `main.go`, the controller receives the hub:

<<< @/code/tutorial/step09/main.go#routes

## Try it

Save. Open the shelf in two different browsers (or a normal and a
private window), logged in with two accounts. Add a book in one: it
appears in the other, without reloading. Delete it: it goes away from
both.

The hub sends the signal to the pages connected to this instance of the
application. When several instances run behind a load balancer, the
module `sse-relay` passes the signals between them through the database.

## Full code of this step

::: details pages.go
<<< @/code/tutorial/step09/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step09/views.templ
:::

::: details main.go
<<< @/code/tutorial/step09/main.go
:::

::: details config/application.yaml
<<< @/code/tutorial/step09/config/application.yaml
:::
