# 0002. Configuration model

Date: 2026-12-05
Status: accepted

## Context

Configuration merges seven sources in a fixed order (defaults, `application.yaml`,
profile files, `.env`, environment, mounted secret files, command line). Every
value must say where it came from, an unknown or mistyped key must stop startup
with the name of its source, and `config.Bind[T](c, prefix)` returns a single
value so wiring code stays short.

## Decision

- Every source produces flat entries `{Key, Value, Origin}`. Values stay
  strings until binding: typing happens in `Bind`, which avoids YAML 1.1
  surprises such as `no` becoming `false`.
- Keys are matched in canonical form: lower case, `-` and `_` removed within a
  segment, `.` separating segments. Environment variables have no segment
  boundaries (`TENON_DATASOURCE_MAX_CONNS`), so they are matched against the
  keys a struct declares at bind time.
- The last source wins. `${VAR:default}` is resolved after merging, with cycle
  detection.
- `Bind` uses reflection, at startup only. Its errors accumulate in the
  `Config`; the facade reads `Err()` after wiring. `BindErr` returns the error
  directly.
- After wiring, `CheckUnused` reports every key no `Bind` consumed, with its
  origin. Reserved variables such as `TENON_PROFILE` are excluded.
- `validate:"required"` is the only validation rule in v0.1. Full validation
  arrives with code generation (v0.4).
- `Secret[T]` never prints its value through `fmt`, `slog`, JSON or text
  marshaling.

## Consequences

- `tenon config` can print every resolved key with its source.
- A typo in a YAML key fails startup instead of being ignored.
