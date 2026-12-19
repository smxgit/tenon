# 3. Routes and typed handlers

Each book gets its own page at `/books/1`, `/books/2`…, and the shelf
gets a JSON API at `/api/books`. On the way, we meet the way Tenon
writes routes: a method per route, with its address in a comment.

## A shelf that can find a book

In `books.go`, give `Book` names for the JSON API, and add a `shelf` type
that holds the books:

<<< @/code/tutorial/step03/books.go#book

<<< @/code/tutorial/step03/books.go#shelf

`List` and `Get` are **methods** of `shelf`: functions called on a shelf,
as in `s.List()`. `Get` returns two values: the book, and `true` when it
was found.

::: tip Go corner
`func (s *shelf) Get(id int64) (Book, bool)` reads: on a `shelf` named
`s`, the method `Get` takes an `id` and returns a `Book` and a `bool`.
The `*` means `s` points to the shelf itself, not to a copy, so every
request sees the same books.

Several requests can run at the same time. The **mutex** `mu` lets one
of them use the books at a time: `Lock` waits for its turn, and `defer
s.mu.Unlock()` releases it when the method returns, whatever happens.
:::

## A controller for the pages

Create `pages.go` again (step 2 deleted it), for a **controller**: a
type whose methods answer requests. It starts with the package line and
the imports:

<<< @/code/tutorial/step03/pages.go#head

Then the controller:

<<< @/code/tutorial/step03/pages.go#controller

The comment `//tenon:get /books/{id}` above `Show` says that `GET
/books/{id}` calls it. `BookID` says what `Show` needs from the request:
the `{id}` of the path, as a number. Tenon reads it before calling `Show`,
so `Show` only deals with books. `/books/abc` is not a book's address:
Tenon answers 404 without calling `Show`.

When there is no such book, `Show` returns the error
`web.NotFound(…)`: Tenon answers 404 with an error page in the layout.

`tenon dev` runs `tenon generate` when you save: it writes, in
`zz_tenon_gen.go`, the code that reads `BookID` and registers the routes
of the comments. That code is plain Go, and you can read it.

::: tip Go corner
A function in Go can return several values, and returns an `error` last
when something can go wrong. `nil` means "no error". The caller checks
it: `if err != nil { … }`.

The text between back quotes after a field, `` `path:"id"` ``, is a
**struct tag**: a note on the field that tools read. Here it tells Tenon
where the value comes from.

More in [Errors](../go/errors).
:::

## A JSON API

Create `api.go` again, with a second controller, under
`/api/books`:

<<< @/code/tutorial/step03/api.go

`List` returns a `[]Book`, not a page: Tenon writes it as JSON, with the
names of the `json` tags.

## Wire them

In `main.go`, mount the two controllers on the same shelf:

<<< @/code/tutorial/step03/main.go#routes

## Link the books

In `views.templ`, make each title a link, and add the page of a book:

<<< @/code/tutorial/step03/views.templ#list

<<< @/code/tutorial/step03/views.templ#page

## Try it

Save. Click a title: its page opens. Try
[http://localhost:8080/books/99](http://localhost:8080/books/99): a
"not found" page. Open
[http://localhost:8080/api/books](http://localhost:8080/api/books): the
books in JSON.

## Full code of this step

::: details books.go
<<< @/code/tutorial/step03/books.go
:::

::: details pages.go
<<< @/code/tutorial/step03/pages.go
:::

::: details api.go
<<< @/code/tutorial/step03/api.go
:::

::: details main.go
<<< @/code/tutorial/step03/main.go
:::

::: details views.templ
<<< @/code/tutorial/step03/views.templ
:::
