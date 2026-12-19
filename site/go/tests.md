# Tests

Go's tests are Go code: functions in files that end with `_test.go`,
run by `go test`. No framework to install.

## A test

<<< @/code/examples/gofor/tests/price.go#code

<<< @/code/examples/gofor/tests/price_test.go#test

A test is a function `TestXxx(t *testing.T)`. `t.Errorf` reports a
failure and goes on; `t.Fatalf` reports and stops the test. This one is
a **table test**: the cases are a list, and one loop checks them all.
Adding a case is one line.

## Run them

| Command | Runs |
| --- | --- |
| `go test ./...` | every test of the module |
| `go test -run TestEuros ./...` | the tests whose name matches |
| `go test -race ./...` | with the race detector, which finds unsynchronised access between goroutines |
| `go test -cover ./...` | and prints the share of code the tests run |

## Examples that check themselves

A function `Example…` in a test file shows how to use a package, and
its `// Output:` comment is checked when the tests run: the examples of
these pages are tests.

## Where Tenon uses it

- A handler is a function: test it by calling it, with a `ctx` and an
  input, and check its result and its error.
- `main_test.go`, written by `tenon new`, starts the whole application
  on a free port and sends it requests; the
  [tutorial](../tutorial/10-ship) adds one that signs up and adds a
  book.
- `tenon dev` runs the tests that a change concerns after each save,
  and the Dev UI shows their result and coverage.
