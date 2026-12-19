# Pages, layouts and htmx

Tenon writes HTML on the server. The pages are
[templ](https://templ.guide) components: functions that take Go values
and write HTML, checked when the program compiles. [htmx](https://htmx.org)
then makes them interactive: a few attributes tell the browser to send
a request in the background and to replace a part of the page with the
answer, without writing JavaScript.

## Components

A `.templ` file holds components. A component looks like a Go function
whose body is HTML:

<<< @/code/examples/pages/views.templ#components

`{ name }` writes a value, escaped: a name that holds `<script>` shows
as text, and does not run. `tenon dev` runs `templ generate` on each
save, which turns each component into a Go function in
`views_templ.go`; a mistake, such as a missing parameter, stops the
build with the file and line.

## Answer with a page

A handler that returns a `web.View` answers HTML. A templ component is
one:

<<< @/code/examples/pages/main.go#hello

A page that takes no input is declared with `a.Page`, as `/` and
`/thanks` here:

<<< @/code/examples/pages/main.go#wire

## The layout

`a.Layout(layout)` wraps every page in the same HTML: the `<head>`, the
navigation, the footer.

<<< @/code/examples/pages/views.templ#layout

`@web.Head()` writes what the page needs in its `<head>`: the htmx
script, a stylesheet link for each `.css` file of `static/`, and the
favicon. `hx-boost:inherited="true"` on `<body>` makes the links and
forms of the page load in the background, without a white flash
between pages. A route or a group can have its own layout with
`web.Layout(...)`.

## A part of the page with htmx

<<< @/code/examples/pages/views.templ#counter

The button sends `POST /count` in the background (`hx-post`), and puts
the answer in place of the element `#counter` (`hx-target`), the whole
element (`hx-swap="outerHTML"`). The handler answers the counter alone:

<<< @/code/examples/pages/main.go#count

Tenon knows a request comes from htmx by its `HX-Request` header:

- the answer is the component alone, without the layout; a request that
  replaces the whole page, such as a boosted link, gets the layout;
- `web.IsHTMX(ctx)` tells the handler, which can answer otherwise to a
  browser without JavaScript;
- `web.Trigger(ctx, "counted")` adds an event that htmx fires in the
  page (`HX-Trigger`), which another part can listen to:
  `hx-trigger="counted from:body"`;
- `web.Retarget(ctx, "#other")` sends the answer to another element.

Tenon adds `Vary: HX-Request` to these answers, so a cache never gives
the fragment to a request that wanted the whole page.

## Forms

A form that does not validate comes back with its problems and what was
typed, with the status 422:

<<< @/code/examples/pages/views.templ#form

<<< @/code/examples/pages/main.go#subscribe

`web.WithStatus(view, 422)` changes the status; htmx 4 still swaps a 422
answer, so the form shows its problem in place. `web.Redirect("/thanks")`
answers `303 See Other` to a browser, and `HX-Redirect` to htmx, which
then loads the page itself. It takes only local paths (`/…`): an address
from the request cannot send people to another site.

## Static files

`static/` is served under `/static`, from the files embedded in the
binary (`//go:embed static` in `main.go`). `web.Asset(ctx, "logo.svg")`
gives a **fingerprinted** URL, such as
`/static/logo.3f9a2c1b8e7d.svg`: the hash changes with the file, so the
browser keeps it a year (`Cache-Control: public, max-age=31536000,
immutable`) and asks for the new one after a deployment. The plain path,
`/static/logo.svg`, is revalidated each time (`no-cache`).

## Full code

::: details views.templ
<<< @/code/examples/pages/views.templ
:::

::: details main.go
<<< @/code/examples/pages/main.go
:::
