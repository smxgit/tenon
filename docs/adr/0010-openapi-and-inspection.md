# 0010 — OpenAPI document and inspection mode

## Status

Accepted.

## Context

v0.4 promises an OpenAPI 3.1 document and `tenon routes`. Routes are
declared in Go, by the application's wiring (`a.GET`, controllers,
groups with access rules), so only the running wiring knows them all; the
types they read and write are known to `tenon generate`, which already
type-checks the package for the JSON codecs (ADR 0009).

## Decision

- **Schemas are generated.** Next to each codec, `tenon generate` writes
  the JSON Schema (2020-12) of the type as encoding/json/v2 writes it:
  named structs become components (`tenonSchemas`), members always
  written are required, pointers may be null, `time.Time` and
  `uuid.UUID` carry their format, what falls back to json/v2 is `{}`.
  For each input struct it registers what `Bind` reads
  (`web.RegisterInput`): parameters (path, query, header, cookie) and the
  body (JSON or form), with the `validate` rules as constraints
  (`minLength`, `maximum`, `enum`, `format: email`…) and the defaults.
- **The document is assembled at startup** from the routes:
  `Router.OpenAPI` takes every typed JSON route, its input description,
  the schema of its output (`Created[T]` gives 201, `NoContent` 204),
  errors as `application/problem+json`, 401 and 403 when the route is not
  public (`x-tenon-access` names the rule). HTML pages and plain handlers
  are left out. The output is deterministic.
- **Served on the management port** at `/openapi.json`, which is not
  meant to be public; `management.openapi.enabled: false` turns it off,
  `management.openapi.title`, `version` and `description` fill the info
  object.
- **Inspection mode.** With `TENON_INSPECT=routes|openapi|config`,
  `tenon.Run` loads the configuration and runs the wiring, then prints a
  JSON description and returns: no component starts, nothing listens,
  logs are discarded. `TENON_INSPECT` is reserved, like `TENON_PROFILE`.
  `tenon routes`, `tenon openapi` and `tenon config` run the package with
  `go run` in this mode and format the result (`-json` for the raw
  output, `-profile` for TENON_PROFILE).

## Consequences

- The document describes the code that runs, groups and access rules
  included, without annotations to keep in step.
- The wiring must not do work that needs the outside world (connecting
  to a database belongs in a component's Start): inspection runs it.
- Schemas describe what the server writes; a request body nested type
  reuses the same component, whose required list is about output.
- The document is checked by tests (structure, determinism, the example's
  paths, generated schemas against random values), not yet against the
  official OpenAPI meta-schema, which needs a JSON Schema validator
  outside the standard library.
