# 6. htmx: update part of a page

Adding a book loads a new page: the form's, then the list's after the
redirect. With
[htmx](https://htmx.org), already loaded by `web.Head()` in the layout,
a form can send its request in the background and replace only a part of
the page with the answer. We write no JavaScript: a few attributes in
the HTML, and handlers that answer a piece of page.

## The form on the list page

The form moves to the list page, above the books. In `views.templ`,
replace `bookList` with `shelf`, which holds the form and the list, each
book with a **Delete** button:

<<< @/code/tutorial/step06/views.templ#list

Below `bookURL`, add `deleteURL`, the address the **Delete** form posts
to:

<<< @/code/tutorial/step06/views.templ#page

and give the form its htmx attributes:

<<< @/code/tutorial/step06/views.templ#form

The attributes say what to do:

| Attribute | Meaning |
| --- | --- |
| `hx-post="/books"` | send the form to `/books` in the background |
| `hx-target="#shelf"` | put the answer in place of the element `id="shelf"` |
| `hx-swap="outerHTML"` | replace the element itself, not only its content |
| `hx-target="closest li"` | for **Delete**: the book's line |

`method` and `action` stay: without JavaScript, the forms still work,
with a full page load. The header's link now goes to the form: `href="/#add"`.

## Answer a part of the page

In `pages.go`, `List` and `Create` share a method that renders the shelf,
and the page `/books/new` goes away:

<<< @/code/tutorial/step06/pages.go#list

<<< @/code/tutorial/step06/pages.go#form

`web.IsHTMX(ctx)` tells whether htmx sent the request. When it did,
Tenon sends the view alone, without the layout: htmx puts it in the
page. A form with problems also comes back as the shelf, with status
422: htmx shows it as well.

Then deleting:

<<< @/code/tutorial/step06/pages.go#delete

Under htmx, `Delete` answers an empty view: htmx replaces the book's
line with nothing, which removes it.

::: tip Go corner
`web.ViewFunc(func(context.Context, io.Writer) error { return nil })` is
a function written in place, with no name: it renders nothing.
`web.ViewFunc` turns it into a view.
:::

## Try it

Save, and add a book: it appears at the top of the list, the form
empties, and the page does not reload. Send the form with a title of
spaces: the message appears and what you typed stays. Delete a book: its
line goes away.

## Full code of this step

::: details pages.go
<<< @/code/tutorial/step06/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step06/views.templ
:::
