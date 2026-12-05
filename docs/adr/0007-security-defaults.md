# 0007 — Security defaults, client resolution and login

## Status

Accepted.

## Context

v0.3 turns the security table of the architecture into code. Each
protection must be on without wiring, and turning one off must be a
visible configuration value. Several choices are not dictated by the
standards and are recorded here.

## Decision

- **Headers on every response** (`security.Headers`, installed by
  `tenon.App`): a Content-Security-Policy with a fresh nonce per request
  and no `unsafe-inline` or `unsafe-eval`, plus `X-Content-Type-Options`,
  `Referrer-Policy: strict-origin-when-cross-origin`,
  `Cross-Origin-Opener-Policy: same-origin` and `X-Frame-Options: DENY`.
  HSTS (one year, no subdomains, no preload unless configured) is sent on
  https requests only. `security.csp: off` disables the policy.
- **htmx without eval.** The policy blocks `hx-on` and `js:` expressions,
  which htmx 4 builds with `Function`. The rest of htmx works: its script
  comes from the same origin and its indicator styles use constructed
  style sheets. Tenon does not give htmx the nonce (`inlineScriptNonce`),
  since htmx would then stamp it on any script found in a swapped
  fragment, injected ones included.
- **CSRF** is `http.CrossOriginProtection`, on by default
  (`security.csrf.off`, `security.csrf.trusted-origins`). No token, so
  htmx needs nothing.
- **Client address.** Forwarding headers are read only from
  `server.trusted-proxies`, and only in the one format named by
  `server.proxy-headers` (`x-forwarded` by default, `forwarded`, `none`).
  A proxy that writes one family usually passes the other through from
  the client, so auto-detection would let clients choose their address.
  The client is the nearest untrusted hop. `server.proxy-protocol` reads
  PROXY v1/v2 headers, from trusted peers only, in the connection's
  goroutine.
- **Certificates in files** are reloaded when their content changes,
  checked during handshakes at most every `server.tls.reload-interval`.
  No goroutine; a pair that does not load keeps the current certificate.
- **Passwords**: PBKDF2-HMAC-SHA256 at 600,000 iterations by default (the
  root module has no dependency); argon2id comes from `starters/argon2`,
  which satisfies `security.Hasher` structurally and does not import
  Tenon. `security.Hashers` migrates schemes at login.
- **Sessions** are server-side. The cookie holds 256 random bits; the store
  is keyed by their SHA-256. Cookie `__Host-session`, `HttpOnly`, `Secure`,
  `SameSite=Lax`; the dev profile uses a plain `session` cookie for HTTP on
  localhost. Idle and absolute timeouts. Nothing is stored before a write.
  The default store is in memory; `a.SessionStore` sets a shared one.
- **Login** (`security.Auth`): an unknown account verifies a dummy hash and
  gets the same 401 body. Failures are limited per login (5 free) and per
  address (20 free, IPv6 by /64) with a delay doubling up to 15 minutes,
  answered with 429 and `Retry-After`. Limits live in memory, per
  instance. Login renews the session token.
- **TOTP** follows RFC 6238; the caller stores the last accepted step to
  refuse replays.

## Consequences

- Applications that used inline `<script>` or `<style>` must add
  `nonce={ security.Nonce(ctx) }` or move the code to static files;
  `style="..."` attributes are blocked too.
- Behind a proxy, `server.trusted-proxies` and, if needed,
  `server.proxy-headers` must match the proxy; `web.ClientIP(ctx)` and
  `web.IsHTTPS(ctx)` then report the client.
- Several instances need a shared session store; rate limits stay per
  instance until a shared limiter exists.
