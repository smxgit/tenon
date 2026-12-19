# Modules and packages

Go code lives in **packages**, and packages live in **modules**.

## A package

A package is a folder of `.go` files that all start with the same
`package` line:

<<< @/code/examples/gofor/modules/shop/shop.go#package

A name that starts with a capital letter, such as `Product`, `New` or
`Label`, is **exported**: other packages can use it. A lowercase name,
such as `price` or `euros`, stays inside its package. There is no
`public` or `private` keyword: the first letter decides.

`package main` is the package that becomes a program: its `main`
function runs when the program starts.

## Import a package

Another package imports it by its path, and uses its exported names
after the package's name:

<<< @/code/examples/gofor/modules/example_test.go#import

<<< @/code/examples/gofor/modules/example_test.go#use

`fmt` and `strings` come from Go's standard library; their path is
short. A package of a module has the module's path, then its folder.

## A module

A module is a project: a folder with a `go.mod` file at its root. It
names the module and lists the modules it uses, with their versions:

```text
module bookshelf

go 1.27

require github.com/smxgit/tenon v0.7.0
```

`go.sum` holds the checksums of those modules: a download that differs
from what was recorded stops the build. Commit both files.

| Command | What it does |
| --- | --- |
| `go get github.com/smxgit/tenon@latest` | adds a module, or changes its version |
| `go mod tidy` | adds what the code imports, removes what it no longer does |
| `go build ./...` | builds every package of the module (`./...`: this folder and below) |

## Where Tenon uses it

- `tenon new` creates a module with one `package main`, the application.
- The modules that need code from outside the standard library, such as
  the database drivers, are separate modules
  (`github.com/smxgit/tenon/starters/sqlite`): your module downloads
  them only if you use them.
- The [tutorial](../tutorial/01-create) starts there.
