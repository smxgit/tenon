# Security defaults

A Tenon application is protected before you write a line of security
code: every answer carries security headers, a Content Security Policy
blocks injected scripts, forms posted from other sites are refused, and
the session lives in a cookie scripts cannot read. Each protection is a
configuration value; turning one off is written down, in plain sight.

## The headers

Every answer, pages, APIs and errors alike, carries:

| Header | Value | Against |
| --- | --- | --- |
| `Content-Security-Policy` | see below | injected scripts (XSS) |
| `X-Content-Type-Options` | `nosniff` | a file read as another type |
| `Referrer-Policy` | `strict-origin-when-cross-origin` | URLs leaking to other sites |
| `Cross-Origin-Opener-Policy` | `same-origin` | other windows reaching yours |
| `X-Frame-Options` | `DENY` | your pages framed by another site (clickjacking) |
| `Strict-Transport-Security` | `max-age=31536000` | a downgrade to plain HTTP |

`Strict-Transport-Security` is sent on HTTPS requests only, directly or
through a [trusted proxy](../reference/configuration), and never for
`localhost` or an IP address.

## The Content Security Policy

The policy tells the browser what the page may load and run. Tenon's
default allows scripts, styles and images from your own site, and
nothing else:

<<< @/code/examples/security/config/application.yaml#security{yaml}

htmx, served from your site, runs as is. An inline `<script>` or
`<style>` runs only if it carries the **nonce** of the response, a
random value that changes on every request:

<<< @/code/examples/security/views.templ#nonce

An attacker who slips a `<script>` into a page cannot guess the nonce,
so the browser refuses to run it. The policy forbids `eval`: htmx's
`hx-on` attributes and `js:` expressions do not run; use a script with
the nonce instead.

Change `security.csp` to allow more, such as images from a CDN
(`img-src 'self' https://cdn.example.com`). `security.csp: "off"` sends
no policy.

## Requests from other sites

A page of another site can make your visitor's browser post a form to
your application, with their cookies (CSRF). Tenon refuses a `POST`,
`PUT`, `PATCH` or `DELETE` that the browser marks as coming from another
origin, a sibling subdomain included (`Sec-Fetch-Site`, or `Origin` for
older browsers), with a 403:

| Request | Answer |
| --- | --- |
| a form of your own pages | passes |
| a form or `fetch` from another site | 403 |
| from an origin in `security.csrf.trusted-origins` | passes |
| from a program, such as `curl`, which sends neither header | passes |

There is no token to put in your forms, so htmx works without setup. A
program is not a browser: it has no visitor's cookies to abuse, and an
API checks its callers otherwise.

`security.csrf.off: true` turns the check off, for an application that
has another defence.

## Sessions

Each browser gets a session, kept on the server; the browser only holds
its random identifier, in a cookie:

<<< @/code/examples/security/main.go#session

`security.SetValue` and `security.GetValue` store and read any value
that encodes in JSON. The cookie is:

- `__Host-session`, `Secure`: sent over HTTPS only, for your domain only
  (`session` over plain HTTP, in the `dev` profile);
- `HttpOnly`: scripts cannot read it;
- `SameSite=Lax`: the browser sends it with requests from other sites
  only when the visitor follows a link to yours.

A session ends after `security.session.idle-timeout` (2 hours) without a
request, and `security.session.absolute-timeout` (7 days) after it
began. A response that sets the cookie is never cached
(`Cache-Control: no-store`).

Sessions live in memory by default, which suits a single instance. With
several instances, or to keep sessions across a restart, store them in
the database:

```go
a.SessionStore(security.NewSQLStore(db))
```

Logging in and out is in [Login](./authentication).

## Turning a protection off

| To | Set |
| --- | --- |
| send no CSP | `security.csp: "off"` |
| accept cross-site forms | `security.csrf.off: true` |
| send no HSTS | `security.hsts.max-age: 0` |

Each is a line of `config/application.yaml`, visible in review and in
`tenon config`.

## Full code

::: details main.go
<<< @/code/examples/security/main.go
:::

::: details views.templ
<<< @/code/examples/security/views.templ
:::

::: details config/application.yaml
<<< @/code/examples/security/config/application.yaml
:::
