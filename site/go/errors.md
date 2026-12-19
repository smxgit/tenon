# Errors

Go has no exceptions. A function that can fail returns an `error` as
its last result, and the caller checks it.

## Return and check

<<< @/code/examples/gofor/errors/example_test.go#sentinel

<<< @/code/examples/gofor/errors/example_test.go#handle

`err != nil` means it failed. The other results are then not to be
used. Each caller decides: handle the error, or return it to its own
caller, often with more context.

## Add context: wrap

<<< @/code/examples/gofor/errors/example_test.go#wrap

`fmt.Errorf` with `%w` **wraps** the error: the message says where it
happened (`invoice of order 7: not found`), and the original error is
still inside.

## Look inside: errors.Is and errors.As

- `errors.Is(err, ErrNotFound)` reports whether `ErrNotFound` is the
  error or is wrapped in it, at any depth.
- `errors.As(err, &target)` finds an error of a given type and gives
  access to its fields:

<<< @/code/examples/gofor/errors/example_test.go#as

Compare errors with these two, not with `==` or by their message: a
wrapped error is not `==` to the original, and messages change.

## Where Tenon uses it

- A handler returns `(Out, error)`. A `*web.Error` is for the client;
  any other error is a 500 whose cause goes to the logs:
  [Errors](../guide/errors).
- `errors.As(err, &e)` finds a `*web.Error` in a test.
- `wire` returns an `error`: returning one stops the start with that
  message.
