# 0004 — Embedded htmx 4

## Status

Accepted.

## Context

Page groups render fragments for htmx and full pages for browsers. The
architecture asks Tenon to ship htmx itself, served under a content-hashed
path, with no CDN and no build step. htmx 4 is the current major version
(npm tag `next`, 4.0.2); htmx 2 is still `latest`.

htmx 4 changes what the server sees and what the client does:

- It sends `HX-Request-Type`: `partial` for targeted swaps, `full` for
  body-level swaps, `hx-select` and boosted links and forms.
- It swaps every response except 204 and 304, 4xx and 5xx included.
- Attribute inheritance is explicit: `hx-boost:inherited="true"`.
- Response headers used by Tenon (`HX-Redirect`, `HX-Trigger`,
  `HX-Retarget`) are unchanged.

## Decision

- Embed htmx 4.0.2 (`htmx.min.js`, 0BSD) in `internal/assets/htmx`.
  `assets.lock` records its npm source, tarball integrity and SHA-256; a test
  fails when the file drifts from the lock.
- A router serves it once it has a Page group, at
  `/_assets/htmx-<version>.<hash>.min.js`, with
  `Cache-Control: public, max-age=31536000, immutable`, an ETag,
  `nosniff`, and a precompressed gzip variant. `web.HTMXPath()` gives the
  path to templates.
- A Page request gets the fragment alone when `HX-Request: true` and
  `HX-Request-Type` is not `full` and it is not a history restore. A request
  without `HX-Request-Type` (htmx 2, hand-written clients) still gets the
  fragment.
- Error views are rendered as swap content, which suits htmx 4's
  swap-everything default.

## Consequences

- Upgrading htmx is a reviewed change: new file, new lock entry, and the
  URL changes so caches never serve a stale script.
- Applications must use htmx 4 attribute syntax (`:inherited`). The crud
  example does.
- `tenon audit` (v0.7) can read `assets.lock` to check htmx against OSV.
