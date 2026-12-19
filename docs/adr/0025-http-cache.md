# 0025 — ETag by hashing the body, and a cache per instance

## Status

Accepted.

## Context

A page or an htmx fragment polled every few seconds is rendered and sent
whole even when nothing changed. Applications also query the database
again and again for data that changes rarely. Compression (ADR 0024)
cuts the size of what is sent, not the number of times it is computed or
sent.

## Decision

- **`web.ETag()`**, per route or group. The handler runs as usual; the
  middleware holds a 200 GET or HEAD body back, up to 1 MiB, and tags it
  with the first 16 bytes of its SHA-256. A request whose If-None-Match
  holds the tag (weak comparison, so the `W/` form of a compressed
  response matches) gets 304 with no body. With no Cache-Control, it sets
  `no-cache`: the browser keeps the response and revalidates each time.
- **Never a tag on a response that sets a cookie.** The session sets its
  cookie when the header goes out, after the middleware decided: the
  middleware asks it to commit first, through a `CommitHeader` method it
  finds in the `Unwrap` chain of the writer. A 304 then never stands for
  a response that changed the session.
- **Left alone:** a response the handler flushes (a stream), a larger
  one, one with its own ETag, or one marked `no-store`.
- **`web.CacheControl(value)`** sets the header of 2xx and 304
  responses that have none; errors keep `no-store`. With `ETag`, in either
  order, the route's value wins over `no-cache`.
- **Package `cache`**: `cache.New[K, V](cache.Options{TTL, MaxEntries})`,
  `Get(ctx, key, load)` with one call of `load` for concurrent misses on a
  key, errors not stored, LRU above `MaxEntries`, expired entries dropped
  when read and, when the cache is full, before evicting. It is a value
  the application creates in its wiring: no module, no configuration.
  It belongs to one instance.

## Rejected

- **ETag from the data** (a version or an update time the handler
  provides): saves the rendering too, but asks each handler for code;
  hashing works on every route as is. A handler that knows its version
  can still set its own ETag, which the middleware leaves alone.
- **Caching whole responses on the server**: the response depends on the
  user, the session and the request headers; getting the key wrong
  shows one user's page to another.
- **A shared cache (Redis)**: a starter, later.

## Consequences

- A tagged route still runs its handler on each request: ETag saves the
  bandwidth and the browser's work, not the server's. The `cache` package
  is there to save the server's.
- A route's response is held in memory up to 1 MiB while it is hashed.
- The load of `cache.Get` runs in its own goroutine: each caller waits
  for it or for its own context, so that one caller giving up does not
  fail the others, and the load is cancelled once no caller waits.
