# Generics

A **generic** function or type works with several types, written once.
The types are **type parameters**, in square brackets.

## A generic function

<<< @/code/examples/gofor/generics/example_test.go#func

`[T cmp.Ordered]` says: `T` is any type whose values can be compared
with `<` and `>`. That requirement is the **constraint**; `any` means no
requirement.

## A generic type

<<< @/code/examples/gofor/generics/example_test.go#type

<<< @/code/examples/gofor/generics/example_test.go#call

Go usually infers the type parameter from the arguments, as for
`Largest([]int{…})`; a type is written with it, `Page[string]`.

## Where Tenon uses it

You use generics in Tenon more than you write them:

- `a.Need[*Catalog]()` finds a value by its type:
  [The application](../guide/app).
- `config.Bind[ShopConfig](a.Config(), "shop")` fills a struct of your
  type: [Configuration](../guide/configuration).
- `config.Secret[string]`, `web.Created[Product]` wrap a value of any
  type.
- `a.GET(path, handler)` reads the input and output types from the
  handler's signature, so the compiler checks them.
- A repository embeds `data.CRUD[Book, int64]`: the entity and its key.
