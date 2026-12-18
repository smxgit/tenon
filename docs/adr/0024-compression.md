# 0024 — gzip on the fly, never for a request another site may have sent

## Status

Accepted.

## Context

Pages, htmx fragments and JSON left a Tenon application uncompressed:
three to five times their gzipped size. Static assets were already
gzipped once at start. Compressing dynamic responses has a known risk,
BREACH: when a response holds a secret of the user and text the request
controls, a page of another site can make the user's browser send many
requests and read, from the size of each compressed response, the
secret one byte at a time. Spring Boot, Django and Rails leave
compression off for that reason, and few applications turn it on.

## Decision

- **On by default**: `server.compression.enabled` (true), for text types
  (`text/*` but server-sent events, JSON, JavaScript, XML, SVG, wasm,
  `+json`, `+xml`) of at least `server.compression.min-size` (1024
  bytes). `web.Compression` is a plain middleware; `tenon` installs it
  before the security headers, sessions and routes.
- **Never for a request another site may have sent with the user's
  credentials.** A request with a `Cookie` or `Authorization` header
  (HTTP Basic credentials a browser adds on its own) is compressed only
  when `Sec-Fetch-Site` is `same-origin` or `none` (typed URL, bookmark).
  BREACH needs the attacker's page to send requests that carry the
  victim's cookies: those are `cross-site` or `same-site`, and are sent
  as is. A request without cookies holds no secret of a user and is
  compressed whatever its origin.
- **Streams stay streams.** Server-sent events, `Range` and HEAD requests,
  responses already encoded or marked `no-transform`, and 204 or 206 are
  not compressed; `Flush` flushes the gzip stream;
  `http.ResponseController` reaches the connection.
- **HTTP semantics.** A compressed response loses its `Content-Length`
  and has a strong ETag made weak; each response of a text type gets
  `Vary: Accept-Encoding`.
- **`web.NoCompression()`** opts a route or group out. The Fetch Metadata
  rule stops a page of another site from measuring responses; it does
  not cover an attacker who also sees the network and makes the victim
  open a page of the site whose URL carries a guess, which that page
  passes to a same-origin fragment (`hx-get` on load): that request is
  compressed. A route that shows a secret next to text an attacker can
  choose takes `NoCompression`.
- **A panic after the response started cuts the connection** instead of
  appending an error message, compressed or not: a truncated response is
  never made to look complete. While compression still holds the start
  back, nothing reached the client and the panic gets a 500. A
  middleware added with `App.Use` sits outside the recovery and sees
  `http.ErrAbortHandler` go through, as with `net/http`.

## Rejected

- **Off by default**: safe, but the cost falls on every application that
  does not know about it.
- **Masking secrets** (random padding, per-response token masking):
  Tenon's CSRF protection puts no token in pages, other secrets are the
  application's, and padding only slows the attack down.

## Consequences

- A logged-in user who arrives from a link on another site gets that
  first page uncompressed; the next ones are compressed.
- A browser without Fetch Metadata (before 2020–2023, depending on the
  browser), or a script, that sends cookies or Authorization gets no
  compression. TLS client certificates are not seen by the rule: an
  application that relies on them for access should turn compression off
  or use `NoCompression`.
- A compressed response loses `Accept-Ranges`: a resumed download asks
  again from the start.
- Every request goes through one more writer; compression costs CPU,
  bounded by the minimum size and pooled gzip writers.
- `tenon dev`'s proxy asks the application for uncompressed responses,
  so that it can still inject its reload script.
