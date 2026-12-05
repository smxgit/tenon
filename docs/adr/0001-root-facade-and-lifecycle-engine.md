# 0001. Root facade and lifecycle engine

Date: 2026-12-05
Status: accepted

## Context

The architecture shows `tenon.Run(func(a *tenon.App) error)` with `a.API`,
`a.Pages`, `a.Config` and `a.Use`, while the repository layout puts the
lifecycle in `app/`. If `app.App` carried the router, the configuration and
the logger, `app/` would import every other core package, and nothing could
import `app/` without pulling in the whole framework.

## Decision

- `app/` is a pure lifecycle engine. It imports the standard library only and
  knows nothing about HTTP, configuration or logging. It registers components,
  starts them in order, stops them in reverse order and holds a typed registry
  used during wiring.
- The root package `tenon` composes `App` from `app.Lifecycle`, `config.Config`,
  the web router, the server and `observe`, and exposes `Run`.
- The typed registry uses a generic key type (`typeKey[T]`), not reflection.
- The registry freezes when the lifecycle starts: no HTTP request can reach it.
- `HealthChecker` lives in `observe`. The facade walks the registered
  components and wires the ones that implement it.

## Consequences

- `app/` is tested in isolation, without a server.
- Starters take `*tenon.App`; the import graph stays acyclic:
  `tenon` → `app`, `config`, `web`, `server`, `observe`.
- A missing component in `Need` panics during wiring; `tenon.Run` recovers it
  and reports a startup error.
