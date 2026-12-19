# 4. A form, validation, errors shown in the page

We add a form to put a book on the shelf. When something is wrong, the
form comes back with what was typed and a message next to the field.

## Add to the shelf

In `books.go`, add a method that puts a book on the shelf with the next
number:

<<< @/code/tutorial/step04/books.go#add

`append` adds an element at the end of a slice and returns the slice.

## The form's input

In `pages.go`, describe what the form sends, and what makes it valid:

<<< @/code/tutorial/step04/pages.go#input

The `form` tags name the fields of the HTML form; `validate:"trim"`
removes the spaces around the text before your code sees it.
`problems` returns a **map** from a field's name to its problem: an
empty map means the form is valid.

::: tip Go corner
A **map** associates keys with values: `map[string]string{}` is an empty
map from text to text, `p["title"] = "is required"` sets a value, and
`problems["title"]` reads one (an empty string when there is none).
`len(m)` is its number of entries.

`utf8.RuneCountInString` counts characters, not bytes: an "é" is one
character but two bytes.
:::

::: info Why not validate in the tags?
Tenon can check fields from tags too (`validate:"required,max=200"`). It
then answers an invalid request itself, with a 422 error, before your
method runs: right for a JSON API, but a form wants to show itself again
with what was typed. So the form checks in a method of its own.
:::

## Show the form and receive it

In `pages.go`, below, two methods: one shows the empty form, the other
receives it:

<<< @/code/tutorial/step04/pages.go#form

When the form has problems, `Create` shows it again with the status 422
(the request was understood, but its content is not valid). Otherwise it
adds the book and answers with `web.Redirect("/")`: the browser goes back
to the list. Thanks to that redirection, reloading the list does not
send the form a second time.

## The form's HTML

In `views.templ`, add the link in the header:

<<< @/code/tutorial/step04/views.templ#layout

and the form at the end of the file:

<<< @/code/tutorial/step04/views.templ#form

`value={ in.Title }` puts back what was typed, and `@problem(…)` shows a
field's message when there is one.

## Try it

Save, click **Add a book**, and send the form with an empty title: the
form comes back with "is required". Type a year like 1200: "must be
between 1450 and 2100". Fill it correctly: you are back on the list,
with your book at the end.

## Full code of this step

::: details books.go
<<< @/code/tutorial/step04/books.go
:::

::: details pages.go
<<< @/code/tutorial/step04/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step04/views.templ
:::
