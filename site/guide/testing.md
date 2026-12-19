# Tests

A Tenon application is tested with `go test`, like any Go program (see
[Tests in Go](../go/tests) for the basics). Two kinds of tests cover
most of it.

## A handler is a function

A typed handler takes a context and a struct and returns a value and an
error: a test calls it directly, with no server.

<<< @/code/examples/testing/main.go#handler

<<< @/code/examples/testing/main_test.go#unit

## The whole application

To test what the handler does not see (the binding of the query,
validation, the JSON, the access rules), a test starts the application,
on random ports with the `dev` profile, and sends it real requests.
`tenon new app` writes this helper in `main_test.go`:

<<< @/code/examples/testing/main_test.go#start

- `tenon.RunContext` runs the application until the context is
  cancelled, and returns what went wrong at start or at shutdown.
- `tenon.WithConfig` replaces the configuration's sources: here the
  profile and the addresses (`:0` picks a free port). `SecretDirs:
  []string{}` keeps the test away from the machine's secret directories.
- `tenon.OnListen` gives the addresses once the servers listen.

<<< @/code/examples/testing/main_test.go#http

Each test gets its own application; for a database, give each its own
too, such as `sqlite.TempDatabase(t)` for `--datasource.url`.

## Run them

```sh
go test ./...
go test -race ./...
```

`tenon dev` runs the affected tests after each change, and the Tests
page of the [Dev UI](./dev-ui) shows the result with coverage. For
background jobs, see [testing jobs](./jobs#watch-and-test).

## Full code

::: details main_test.go
<<< @/code/examples/testing/main_test.go
:::
