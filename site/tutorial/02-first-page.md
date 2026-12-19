# 2. A first page and a layout

We describe a book in Go, put three books on the shelf, and show them on
the home page, inside a layout shared by every page.

## Describe a book

Create a file `books.go` next to `main.go`. Like every Go file of the
folder, it starts with the package line:

<<< @/code/tutorial/step02/books.go#head

Then the book:

<<< @/code/tutorial/step02/books.go#book

`Book` is a **struct**: a type made of named fields, each with its own
type. `int64` is a whole number, `string` a piece of text, `int` a whole
number for the year.

::: tip Go corner
In Go, the type comes after the name: `Title string` reads "Title, a
string". A name that starts with a capital letter (`Book`, `Title`) can
be used from other packages; one that starts with a lowercase letter
(`sample`, `wire`) stays inside its package.
:::

Below it, in the same file, put three books on the shelf:

<<< @/code/tutorial/step02/books.go#sample

`[]Book{…}` is a **slice** of books: a list that can grow. Until step 5,
the shelf lives in this variable, so it starts again from these three
books each time the program restarts.

## Show the books

Replace the content of `views.templ` with this. First the package line
and the imports:

<<< @/code/tutorial/step02/views.templ#head

Then the layout, which now has a header with a link to the home page:

<<< @/code/tutorial/step02/views.templ#layout

Then the list:

<<< @/code/tutorial/step02/views.templ#list

A templ **component** looks like a Go function: `bookList` takes the
books and writes HTML. `for _, b := range books` repeats the `<li>` for
each book, and `{ b.Title }` writes the title, escaped so that a title
holding `<script>` shows as text and does not run.

::: tip Go corner
`for i, v := range list` walks a slice: `i` is the position and `v` the
element. `_` throws away a value you do not need, here the position.
`strconv.Itoa` turns a number into text (*Itoa*: integer to ASCII).
:::

## Route the page

In `main.go`, replace the three routes of the demo in `wire` with the
list:

<<< @/code/tutorial/step02/main.go#routes

and delete `pages.go` and `api.go`, which served the demo.
`a.Page("/", bookList(sample))` answers `/` with the list, inside the
layout given to `a.Layout`.

The tests of `main_test.go` checked the demo too: delete the functions
`TestGreetFragment` and `TestHelloAPI`, and keep the rest. `TestHome`
still checks that the home page answers with its stylesheet.

## Try it

Save: the browser shows **Bookshelf** and the three books. Run the tests:

```sh
go test ./...
```

## Full code of this step

::: details books.go
<<< @/code/tutorial/step02/books.go
:::

::: details views.templ
<<< @/code/tutorial/step02/views.templ
:::

::: details main.go
<<< @/code/tutorial/step02/main.go
:::

::: details main_test.go
<<< @/code/tutorial/step02/main_test.go
:::
