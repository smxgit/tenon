# Struct tags

A **struct tag** is a string after a field, between backquotes. It does
nothing by itself: a package reads it to know how to handle the field.

<<< @/code/examples/gofor/tags/example_test.go#struct

A tag holds `key:"value"` pairs separated by spaces. Each package reads
its own key and ignores the others: `json` for `encoding/json`,
`validate` for Tenon's checks.

## A tag at work: JSON

<<< @/code/examples/gofor/tags/example_test.go#json

```text
{"id":1,"name":"Green tea","price_cents":450}
```

`json:"price_cents"` renames the field, and `json:"-"` keeps `Notes` out.

## Read a tag

A program reads tags through `reflect`:

<<< @/code/examples/gofor/tags/example_test.go#read

A mistake in a tag, such as `json:name` without the quotes, is not a
compile error: `go vet` reports it. Tenon's `tenon generate` reports its
own tags' mistakes, with the file and line.

## Where Tenon uses it

| Tag | Read by | See |
| --- | --- | --- |
| `path`, `query`, `form`, `header`, `cookie`, `file` | the generated input code | [Routing](../guide/routing#inputs) |
| `validate`, `default` | the generated input code | [Routing](../guide/routing#inputs) |
| `json` | the generated JSON code | [JSON APIs](../guide/json-api) |
| `cfg`, `default`, `validate` | `config.Bind` | [Configuration](../guide/configuration) |
| `db` | the generated repositories | the [tutorial's database](../tutorial/05-database) |

Tenon reads them when the code is generated, or at startup for the
configuration, never on each request.
