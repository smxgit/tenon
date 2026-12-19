# Interfaces

An **interface** is a set of methods. Any type that has those methods
satisfies it, without saying so.

## Define and satisfy

<<< @/code/examples/gofor/interfaces/example_test.go#define

`Email` and `Log` never mention `Notifier`: having `Notify(string)
error` is enough. Code written against the interface works with both:

<<< @/code/examples/gofor/interfaces/example_test.go#use

<<< @/code/examples/gofor/interfaces/example_test.go#call

`io.Writer`, an interface of the standard library with one method,
`Write`, lets `Log` write to the terminal, a file, a network
connection, or a `strings.Builder` in a test.

## Small interfaces

Go's interfaces are small, often one method: `io.Reader`, `io.Writer`,
`fmt.Stringer`, `error` itself (`Error() string`). The function that
needs a behaviour declares the interface, with only the methods it
calls; the types that provide it do not need to know.

## Where Tenon uses it

- `web.View` is an interface: a templ component, a `web.Template`, a
  `web.Redirect` are all views. See [Pages](../guide/pages).
- A component implements `Start`, `Stop` or `CheckHealth` only if it
  needs them: Tenon checks which methods it has. See
  [The application](../guide/app).
- `web.Rule` (`Authorize`, `String`) is how you write an access rule.
  See [Routing](../guide/routing#access-rules).
- A middleware is a function from `http.Handler` to `http.Handler`, an
  interface of `net/http`.
