# 0009 — Generated JSON codecs and zero reflection per request

## Status

Accepted.

## Context

The v0.4 exit criterion is zero reflection per request. Tenon's own
request path already used none, but every JSON response and request body
went through encoding/json/v2, which walks values with package reflect,
and so did the session, read on every request. The question was whether
the criterion covers the standard library: we decided it does, for JSON.

## Decision

- **tenon generate type-checks the package** with go/types. Dependencies
  come from the export data that `go list -export -deps` writes, the
  approach of golang.org/x/tools/go/packages with the standard library
  only. Type errors are tolerated, since code may use what the generated
  file declares; a type that cannot be resolved is left to json/v2.
- **Codecs are functions, not methods.** For every type a handler returns
  (`web.Created[T]` gives T, views and `web.NoContent` none) and every
  type it reaches, the generated file has `tenonEncodeX` and
  `tenonDecodeX`, and an `init` function registers the handler types with
  `web.RegisterJSON`. Methods such as `MarshalJSONTo` would change how
  the application's own `json.Marshal` calls behave, with options the
  generated code does not honour; functions only serve Tenon's request
  path. The registry is keyed by a generic type, without reflect.Type.
- **Same output as encoding/json/v2**: field names and embedding with
  the depth rule, `omitempty` and `omitzero`, nil slices and maps as `[]`
  and `{}`, null as the zero value, strict integers and map keys,
  standard base64, RFC 3339 times, ES6 float formatting, sorted keys under
  `json.Deterministic`, methods `MarshalJSONTo`, `MarshalJSON` and
  `MarshalText` (and their unmarshal side) called directly. Other tag
  options, quoted names and malformed tags are generation errors; so is
  `time.Duration`, which json/v2 refuses too.
- **Request bodies** are decoded by the generated `Bind` through
  `bind.JSONBody`, field by field, unknown members and non-JSON fields
  refused.
- **Fallback**: interfaces, and types the generated file cannot name
  (unexported types of other packages), use json/v2. Their codec is
  marked `Reflective`, and so is the route (`web.Route.ReflectJSON`), for
  `tenon routes` to show.
- **Proof**: `internal/gen/jsontest` compares the generated codecs with
  json/v2 on random values, edge cases and a fuzz test.
  `examples/crud/reflect_test.go` profiles the server under load and
  fails on any request-handling stack in `reflect` or `encoding/json/v2`.
  It found the session record and the session user, now encoded by hand.

## Consequences

- `tenon generate` runs `go list -export`, about 0.3 s once the build
  cache is warm.
- html/template evaluates templates by reflection: pages written with it
  are the documented exception. templ views are generated Go.
- Passkey ceremonies still go through json/v2 (WebAuthn structures,
  client data). They are rare routes; their codecs can come later.
- Benchmarks: a typed JSON handler with a codec is slightly faster than
  the same handler written with net/http and json.Marshal.
