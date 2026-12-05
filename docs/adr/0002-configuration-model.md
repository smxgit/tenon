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
- The last source wins. A value set at a key replaces everything lower-ranked
  sources set below it: a list in a profile file replaces the whole base list,
  and `TENON_HOSTS=a,b` replaces a YAML list.
- `${NAME:default}` is resolved when a value is read: NAME is looked up in the
  environment (`.env` included), then as a configuration key, with cycle
  detection. `$${` is a literal `${`.
- `application.yaml` is read before `application.json` at the same level. An
  `application.yml` file is an error, never silently ignored.
- Command-line arguments are read only in the form `--key=value`, up to `--`.
- Variables injected for a Kubernetes Service (`P_SERVICE_HOST`,
  `P_SERVICE_PORT[_NAME]`, `P_PORT`, `P_PORT_<n>_<proto>[...]`) are not
  configuration: a Service named `tenon-x` yields `TENON_X_...` variables.
  They are skipped only when the companion `P_SERVICE_HOST` is present, so a
  typo such as `TENON_SERVR_PORT` is still reported. They stay available to
  `${}` interpolation.
- Files in secret directories are never reported as unknown keys: such
  directories (`/run/secrets`) are often shared. Their values are always
  masked.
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
