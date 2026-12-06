# 0019 — Modules and dev mode

## Status

Accepted.

## Context

v0.8 offers many cross-cutting features (e-mail, jobs, SSE, uploads,
cache, i18n…) and a Dev UI with continuous tests (design:
`docs/superpowers/specs/2026-12-06-v0.8-dev-ui-modules-design.md`).
The constraints:
- Wiring stays explicit in `main`: no detection by classpath or import
  side effect.
- The root module has no dependency; a binary links only what it uses.
- Features must be easy to discover and their documentation must not
  drift from the code.
- No dev code in a production binary, and no Dev UI reachable from
  another machine.

## Decision

- **A module is one line.** A module package exposes a constructor that
  returns a `tenon.Module`; the wiring function calls
  `a.Install(mail.Module(mailFiles))`. `Install` runs the module at once,
  so the code after it can `Need` what the module provides; its errors
  are reported with the other wiring errors. `App.Add` already registers
  lifecycle components, hence another name. Switching features on by
  configuration (`mail.enabled: true`) was rejected: every binary would
  carry every feature and activation would stop being visible in code.
- **A catalog in the CLI.** `internal/catalog` lists every feature,
  existing ones included, with their real wiring (`a.Database(...)` for
  databases, a printed snippet when the wiring needs the user's own
  objects, configuration keys only for ACME and OpenAPI). Each entry's
  configuration keys, summaries and examples are generated from the
  configuration structs, package docs and `Example` functions by
  `go run ./internal/catalog/gen`; a test fails when the generated file is
  stale. `tenon add` shows a diff before changing anything.
- **Dev mode is a hybrid.** `tenon dev` serves the Dev UI and keeps what
  must survive restarts (build state, test results, captured e-mails).
  The application, built with the build tag `tenondev`, adds a JSON API
  on its management socket for live data, and pushes events to
  `tenon dev` over the unix socket named by `TENON_DEV_SOCKET`, a reserved
  variable. All tagged code lives in `internal/devmode`, so `tenon build`
  and `tenon release` refuse a binary with a symbol of that package.

## Consequences

- Adding a feature is `tenon add <name>`, and removing it is deleting
  its line; startup already fails on the configuration keys it leaves.
- A new module comes with its configuration struct, package doc and
  `Example`, and a catalog source entry; the generator does the rest.
- The Dev UI shows the application's real state without being lost at
  each restart, at the cost of two channels (the dev API and the dev
  socket) between `tenon dev` and the application.
