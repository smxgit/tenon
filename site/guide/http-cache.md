# Compression and HTTP cache

Tenon makes responses small and lets browsers keep what does not change.
Compression and the cache of static files work with nothing to write;
two route options let a response be kept or revalidated.

## Compression

Every text response (HTML, CSS, JavaScript, JSON, XML, SVG…) of at
least 1 KiB is compressed with gzip for the browsers that accept it.
Each gets `Vary: Accept-Encoding`, so a cache keeps the two versions
apart.

| Key | Default | |
| --- | --- | --- |
| `server.compression.enabled` | `true` | |
| `server.compression.min-size` | `1024` | the smallest body, in bytes, worth compressing |

A request with cookies or an `Authorization` header is compressed only
when the browser states, in `Sec-Fetch-Site`, that the site itself or
the user sent it. Another site could otherwise measure the compressed
size of a page holding the user's secrets and guess them (the BREACH
attack). Current browsers send this header, so your own pages are still
compressed.

One case remains: a page of your own site that shows a secret next to
text the visitor chose, such as a search term from the URL. Give such a
route `web.NoCompression()`.

Server-sent events, `HEAD` and `Range` requests and responses already
encoded are never compressed.

## Route options

<<< @/code/examples/httpcache/main.go#wire

| Option | Effect |
| --- | --- |
| `web.CacheControl("public, max-age=60")` | sets `Cache-Control` on successful responses (2xx and 304); errors keep `no-store` |
| `web.ETag()` | adds an `ETag` to `GET` responses; a browser that sends it back in `If-None-Match` gets `304 Not Modified` without a body |
| `web.NoCompression()` | never compressed |

`CacheControl` and `ETag` apply to a route or, given to a group, to each of its routes.

### CacheControl

`max-age` is how many seconds the browser reuses the response without
asking. `public` lets shared caches (a CDN, a proxy) keep it as well:
use it only for a response that is the same for everyone. For a
response that depends on the user, write `private, max-age=60`.

### ETag

With `web.ETag()`, the browser asks each time, but while the response
is the same the answer is an empty `304`. An htmx fragment polled every
few seconds then costs almost nothing. Without its own `Cache-Control`,
the route gets `no-cache`: keep the response, but check it before using
it.

`web.ETag` computes the tag from the body, which it holds back, up to
1 MiB. It leaves alone responses that set a cookie, marked `no-store`,
larger, or streamed.

## Static files

Files of `static/` are served under `/static` with a **fingerprint**,
part of their content's hash, in the name: `web.Asset(ctx, "app.css")`
gives `/static/app.3f2a9c1b7d0e.css`, and `web.Head()` links the
`.css` files at the root of `static/`.

| URL | `Cache-Control` |
| --- | --- |
| fingerprinted name | `public, max-age=31536000, immutable`: kept a year, never asked again |
| plain name `/static/app.css` | `no-cache` |
| an old fingerprint | a `307` redirect to the current file |

A change to the file changes its name, so browsers never use an old
version, and a page rendered before a deployment still finds its
files. Always link static files with `web.Asset`.

## Full code

::: details main.go
<<< @/code/examples/httpcache/main.go
:::
