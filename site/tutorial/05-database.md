# 5. A database

Until now the shelf started again from three books at each restart. We
keep the books in [SQLite](https://sqlite.org), a database held in one
file, with no server to install. Tenon writes the SQL queries for us.

## Add SQLite

In the project's folder, while `tenon dev` runs in another terminal:

```sh
go tool tenon add sqlite
```

`tenon add` shows what it is going to change and asks before writing:

- in `main.go`, the import of the SQLite starter, a variable that embeds
  the folder `migrations` in the program, and in `wire` the line
  `db := a.Database(sqlite.Driver())` followed by the migrations;
- in `config/application.yaml`, the keys of the database, commented, as
  a reminder;
- a folder `migrations` with a `README.md` that explains it;
- in `go.mod`, the new dependency.

The database needs an address. On your computer, put it in
`config/application-dev.yaml`, at the end:

<<< @/code/tutorial/step05/config/application-dev.yaml#datasource{yaml}

`sqlite:bookshelf.db` is a file `bookshelf.db` in the folder where the
program runs. `migrate-on-start` creates or updates the tables at start,
which is right on your computer; in production, migrations are a step of
the deployment ([step 10](./10-ship)). Add `*.db`, `*.db-shm` and `*.db-wal`
to `.gitignore`, so that the database, and the two files SQLite writes
next to it while it works, are not committed.

## The table

A **migration** is a SQL file that changes the database. Create
`migrations/0001_books.up.sql`:

<<< @/code/tutorial/step05/migrations/0001_books.up.sql

and `migrations/0001_books.down.sql`, which undoes it:

<<< @/code/tutorial/step05/migrations/0001_books.down.sql

Tenon applies the migrations in the order of their number, once each,
and remembers which ones it applied.

## The repository

Replace the content of `books.go`. `Book` gains the date it was added,
and the shelf of memory gives way to a **repository**, the table seen
from Go:

<<< @/code/tutorial/step05/books.go

You write only the interface: `tenon generate` writes `NewBookRepo` and
its methods in `zz_tenon_gen.go`. `data.CRUD[Book, int64]` brings the
usual ones (`FindByID`, `Insert`, `DeleteByID`…), and the query of
`FindAllByOrderByCreatedAtDescIDDesc` comes from its name: every book,
the newest first.

::: tip Go corner
An **interface** lists methods without saying how they work: any type
that has them can be used where the interface is expected. The code
generated in `zz_tenon_gen.go` is one such type, and a test could use
another one, held in memory.

`data.CRUD[Book, int64]` is a **generic** type: the same interface for
any entity, here given the type of the entity (`Book`) and of its key
(`int64`).

More in [Interfaces](../go/interfaces).
:::

## Use it

`main.go` now opens the database and gives the repository to the
controllers, in place of the shelf:

<<< @/code/tutorial/step05/main.go#routes

The whole file, as `tenon add` left it and with this change:

::: details main.go
<<< @/code/tutorial/step05/main.go
:::

The controllers keep their methods, with the repository in place of the
shelf. Each method now receives a `ctx` and passes it to the database:

<<< @/code/tutorial/step05/pages.go#controller

<<< @/code/tutorial/step05/pages.go#form

<<< @/code/tutorial/step05/api.go#api

::: tip Go corner
A `context.Context` (`ctx`) goes with a request from start to end. When
the visitor closes the page, or the request takes too long, the context
is cancelled, and the database stops working for nothing.
`errors.Is(err, data.ErrNotFound)` asks whether the error is "not found",
whatever it was wrapped in.

More in [context.Context](../go/context).
:::

An empty shelf now says so, in `views.templ`:

<<< @/code/tutorial/step05/views.templ#list

## The tests

`go test ./...` starts the application with the `dev` profile, which now
points to `bookshelf.db`. So that the tests use a database of their own,
give `start` in `main_test.go` a database in a temporary folder:

<<< @/code/tutorial/step05/main_test.go#start

## Try it

Save. `tenon dev` restarts, creates `bookshelf.db` and the table: the
shelf is empty. Add two books, stop `tenon dev` with Ctrl+C, start it
again: the books are still there, the newest first.

## Full code of this step

::: details books.go
<<< @/code/tutorial/step05/books.go
:::

::: details pages.go
<<< @/code/tutorial/step05/pages.go
:::

::: details api.go
<<< @/code/tutorial/step05/api.go
:::

::: details views.templ
<<< @/code/tutorial/step05/views.templ
:::

::: details main_test.go
<<< @/code/tutorial/step05/main_test.go
:::

::: details config/application.yaml
<<< @/code/tutorial/step05/config/application.yaml
:::

::: details config/application-dev.yaml
<<< @/code/tutorial/step05/config/application-dev.yaml
:::

::: details migrations/README.md
<<< @/code/tutorial/step05/migrations/README.md
:::

::: details .gitignore
<<< @/code/tutorial/step05/.gitignore
:::
