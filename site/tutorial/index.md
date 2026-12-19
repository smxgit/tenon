# Tutorial: a shared bookshelf

In this tutorial you build, step by step, a small application where
people add the books they own and see each other's books appear.
At the end it has accounts, a database, book covers, a page that updates
live, tests, and an image you can run in a container.

```text
┌──────────────────────────────────────────────┐
│ Bookshelf                 Add a book  Log out│
├──────────────────────────────────────────────┤
│ Bookshelf                                    │
│  [cover] Dune — Frank Herbert, 1965   Delete │
│  [cover] Learning Go — Jon Bodner, 2024      │
│  …       (a book added by someone else       │
│           appears here without reloading)    │
└──────────────────────────────────────────────┘
```

## Before you start

You need Go and the `tenon` command: see [Installation](../guide/installation).
No knowledge of Go is assumed: the **Go corner** boxes explain each notion
the first time the tutorial uses it, and the [Go for Tenon](../go/modules)
pages go further.

A new file is first shown from its top: the `package` line and the
imports. In a Go file you change, the snippets leave the imports out:
your editor adds them when you save (VS Code with the Go extension,
GoLand). In a `.templ` file it does not, so the page shows them when
they change.

Every step ends with the full code of the files it changes. If something
does not work, compare your files with it.

## The steps

1. [Create the project](./01-create)
2. [A first page and a layout](./02-first-page)
3. [Routes and typed handlers](./03-routes)
4. [A form, validation, errors shown in the page](./04-form)
5. [A database: migration, entity, generated repository](./05-database)
6. [htmx: update part of a page](./06-htmx)
7. [Accounts: sessions, login, access rules](./07-accounts)
8. [Uploads: a book cover](./08-covers)
9. [Realtime: other people see a new book appear](./09-realtime)
10. [Tests, build, and deployment in a container](./10-ship)
