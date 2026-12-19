# 8. Uploads: a book cover

A book can now have a cover: an image sent with the form, kept by
Tenon's files module, and shown in the list.

## Add the files module

```sh
go tool tenon add files
```

It adds to `main.go` the import and the line `a.Install(files.Module())`,
to `config/application.yaml` the keys of the module, commented, and to
`.gitignore` the folder `/data/files/`, where the files go on your
computer.

The module keeps files in two **zones**: `files.Public`, served by Tenon
under `/files/` to anyone, and `files.Private`, which only your handlers
send, after checking who asks. A cover is public.

## Where the cover goes

A third migration, `migrations/0003_cover.up.sql`, gives each book the
key of its cover:

<<< @/code/tutorial/step08/migrations/0003_cover.up.sql

and `migrations/0003_cover.down.sql`:

<<< @/code/tutorial/step08/migrations/0003_cover.down.sql

In `books.go`, `Book` gains `Cover`; `json:"-"` keeps it out of the API:

<<< @/code/tutorial/step08/books.go#book

## Receive the file

In `pages.go`, `BookInput` gains a file field:

<<< @/code/tutorial/step08/pages.go#input

The `validate` tag is required on a file: at most 5 MB, and one of three
image types. Tenon reads the type from the file's first bytes, not from
its name: a text file called `fake.png` is refused. It checks the file
before `Create` runs, so a refused file shows the error page, which now
lists the fields in error.

`Create` saves the file, then the book with the file's key. If the book
cannot be saved, the file is deleted, so that no file stays without its
book. `Delete` deletes the cover with the book:

<<< @/code/tutorial/step08/pages.go#form

<<< @/code/tutorial/step08/pages.go#delete

The controller receives the store from the module, in `main.go`:

<<< @/code/tutorial/step08/main.go#routes

`a.Need[*files.Store]()` asks the application for the `*files.Store`
that `files.Module()` provides.

## Show it

In `views.templ`, the imports gain the `files` package:

<<< @/code/tutorial/step08/views.templ#head

The form sends files (`enctype="multipart/form-data"`),
and `accept` lets the browser offer only images:

<<< @/code/tutorial/step08/views.templ#form

The list shows the cover, at the address `store.URL` gives:

<<< @/code/tutorial/step08/views.templ#list

The error page lists the fields in error:

<<< @/code/tutorial/step08/views.templ#errors

## The tests

So that `go test` does not write in `data/files`, give `start` a folder
of its own:

<<< @/code/tutorial/step08/main_test.go#start

## Try it

Save, and add a book with a cover: it appears in the list. Choose a file
that is not an image (rename a text file to `.png`): the error page says
what is wrong.

## Full code of this step

::: details books.go
<<< @/code/tutorial/step08/books.go
:::

::: details pages.go
<<< @/code/tutorial/step08/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step08/views.templ
:::

::: details main.go
<<< @/code/tutorial/step08/main.go
:::

::: details main_test.go
<<< @/code/tutorial/step08/main_test.go
:::

::: details config/application.yaml
<<< @/code/tutorial/step08/config/application.yaml
:::

::: details .gitignore
<<< @/code/tutorial/step08/.gitignore
:::
