# 0020 — Dev hooks for modules

## Status

Accepted.

## Context

A module, such as `mail`, must behave differently under `tenon dev`. It
captures messages instead of sending them, and the Dev UI shows its
templates. ADR 0019 keeps every piece of dev code in `internal/devmode`,
which only builds with the `tenondev` tag. `tenon build` refuses a
binary that holds it.

A module cannot import `internal/devmode`: it would not build without
the tag. And `internal/devmode` cannot import the module, because the
module already imports `tenon`.

## Decision

A small untagged package, `internal/devhook`, carries the hooks between
the two sides.

- **The registry.** It is keyed by the application (`*tenon.App`), so
  several applications in one process, such as tests, never share
  hooks.
- **The dev side.** The tagged root file enables the package at init.
  Before wiring, it sets the capture function of the application when
  `TENON_DEV_SOCKET` is set and the `dev` profile is active. After
  wiring, it reads what the modules registered, for the dev API.
- **The module side.** A module reads its hooks while installing, such
  as `devhook.Capture(a)`, and registers what it shows, such as
  `devhook.SetMail(a, …)`.
- **Outside dev builds.** The package stays disabled: setters do nothing
  and every hook is nil, so a production binary sends real e-mail and
  holds no dev code.

## Consequences

- The public API does not change: no exported hook on `App` or on
  modules.
- A module's dev behavior is a nil check, which tests drive by enabling
  the package.
- Hooks are forgotten when the application stops.
