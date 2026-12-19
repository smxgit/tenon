# 7. Accounts

The shelf is shared, but anyone can use it, and nobody knows who added
what. We add accounts: people sign up with an email and a password, the
shelf needs an account, each book shows who added it, and only they can
delete it.

## Closed by default

In `main.go`, the first line of `wire` changes: every route now needs a
logged-in account, unless it says otherwise.

<<< @/code/tutorial/step07/main.go#access

Tenon checks it before calling a handler: a visitor who is not logged in
gets 401 ("login required"), and a route you forget to open stays
closed. The stylesheet and htmx stay public.

## The accounts table

A second migration, `migrations/0002_accounts.up.sql`, creates the
accounts and records who added each book:

<<< @/code/tutorial/step07/migrations/0002_accounts.up.sql

and `migrations/0002_accounts.down.sql` undoes it:

<<< @/code/tutorial/step07/migrations/0002_accounts.down.sql

`email` is `UNIQUE`: the database refuses two accounts with the same one.

## The accounts in Go

Create `users.go`. First the package line and the imports:

<<< @/code/tutorial/step07/users.go#head

Then the entity and its repository, as for books:

<<< @/code/tutorial/step07/users.go#user

Then `Users`, which creates accounts and finds one by its email:

<<< @/code/tutorial/step07/users.go#users

The password is never stored: only a **hash** of it, from which it
cannot be found again. When two people sign up with the same email, the
database refuses the second one, and `Create` turns that into the
message "is already registered".

::: tip Go corner
`security.NewAuth` needs something that has a method
`Account(ctx, login) (security.Account, error)`: an interface. `Users`
has it, so it can be given. In Go, a type does not say which interfaces
it implements: having the methods is enough.

More in [Interfaces](../go/interfaces).
:::

## Sign up, log in, log out

Create `auth.go`, a controller whose routes say `public`. Its package
line and imports:

<<< @/code/tutorial/step07/auth.go#head

Then the controller:

<<< @/code/tutorial/step07/auth.go#controller

<<< @/code/tutorial/step07/auth.go#signup

<<< @/code/tutorial/step07/auth.go#login

`security.PBKDF2{}.Hash` computes the hash of the password, slow on
purpose. `p.auth.Check` compares a password with the hash, and slows
down repeated failures, per account and per address, against guessing.
Its message is the same whether the email or the password is wrong, so
that it does not tell which emails have an account.

The session keeps who is logged in. We keep the email in it too, to show
it:

<<< @/code/tutorial/step07/auth.go#session

`security.SetUser` also gives the session a new token: a token known
before the login is worth nothing after it.

## Who added a book

`Book` gains `AddedBy`:

<<< @/code/tutorial/step07/books.go#book

In `pages.go`, `shelf` passes the logged-in email to the view, `Create`
records it, and `Delete` refuses (403) a book someone else added:

<<< @/code/tutorial/step07/pages.go#list

<<< @/code/tutorial/step07/pages.go#form

<<< @/code/tutorial/step07/pages.go#delete

## The pages

In `views.templ`, the imports gain `net/http` (the
editor does not add imports in a templ file):

<<< @/code/tutorial/step07/views.templ#head

The header shows the account and a **Log out** button, or the links to
log in and sign up:

<<< @/code/tutorial/step07/views.templ#layout

The list shows who added each book, and a **Delete** button on your own
books only:

<<< @/code/tutorial/step07/views.templ#list

At the end of the file, the two forms, and a page for errors that offers
to log in when the visitor is not:

<<< @/code/tutorial/step07/views.templ#accounts

<<< @/code/tutorial/step07/views.templ#errors

## Wire it

In `main.go`, the sessions go in the database, so that a restart of
`tenon dev` keeps you logged in, the pages show their errors with
`errorPage`, and the new controller is mounted:

<<< @/code/tutorial/step07/main.go#routes

::: tip Go corner
`func(e *web.Error) web.View { return errorPage(e) }` is a function
written in place: it turns `errorPage`, which returns a templ component,
into the kind of function `web.ErrorView` takes.
:::

## The tests

The home page now needs an account: `TestHome` in `main_test.go` checks
the login page instead, which is public:

<<< @/code/tutorial/step07/main_test.go#home

## Try it

Save. The shelf says "login required": sign up, and the shelf appears
with your email in the header. Add a book, log out, sign up with another
email: the book shows "added by" the first one, without a **Delete**
button.

The books added before this step have no owner (`added_by` is empty), so
nobody can delete them. To start again from an empty shelf, stop `tenon
dev`, delete `bookshelf.db`, and start it again: the migrations create
the tables anew.

## Full code of this step

::: details users.go
<<< @/code/tutorial/step07/users.go
:::

::: details auth.go
<<< @/code/tutorial/step07/auth.go
:::

::: details books.go
<<< @/code/tutorial/step07/books.go
:::

::: details pages.go
<<< @/code/tutorial/step07/pages.go
:::

::: details views.templ
<<< @/code/tutorial/step07/views.templ
:::

::: details main.go
<<< @/code/tutorial/step07/main.go
:::

::: details main_test.go
<<< @/code/tutorial/step07/main_test.go
:::
