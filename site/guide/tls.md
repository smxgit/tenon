# TLS and certificates

Outside the `dev` profile, a Tenon server does not start without TLS:
you choose where the certificate comes from with `server.tls.mode`.

```text
server: server.tls.mode is required: acme (or set server.domains), files, or off behind a TLS-terminating proxy
```

| Mode | The certificate |
| --- | --- |
| `acme` | obtained and renewed from an ACME authority, Let's Encrypt by default |
| `files` | PEM files you provide, reloaded when they change |
| `local` | issued on the fly by the local authority of `tenon cert install`, for development and internal networks |
| `off` | none: a proxy in front terminates TLS |

Every mode accepts TLS 1.2 and above. Under `dev` with no mode, the
server listens over plain HTTP, on a loopback address only.

## acme

```yaml
server:
  domains: [shop.example.com] # acme becomes the default mode
  tls:
    acme:
      email: ops@example.com
      agree-tos: true
```

| Key | Default | |
| --- | --- | --- |
| `server.tls.acme.challenge` | `tls-alpn-01` | port 443 must reach the server; `http-01` needs port 80 on `server.http-addr` |
| `server.tls.acme.directory` | `letsencrypt` | `letsencrypt-staging` for tests, or another authority's URL |
| `server.tls.acme.store-dir` | `data/acme` | the account key and certificates: share it between instances of the same domains |
| `server.tls.acme.ca-file` | | roots of an internal authority |

`server.http-addr: ":80"` adds a plain HTTP listener that redirects to
HTTPS, for the domains only, and answers the `http-01` challenges.

## files

<<< @/code/examples/production/config/application-prod.yaml#prod{yaml}

The files are checked for a new certificate at most every
`server.tls.reload-interval` (10 s): renew them in place and the server
uses the new one without a restart.

## local

```sh
go tool tenon cert install
```

creates a local certificate authority and adds it to the system's trust
store (Firefox and Java keep their own: add `rootCA.pem` there). With
`server.tls.mode: local`, the server issues certificates on the fly,
for `localhost`, `.test`, `.internal`, `.lan`, `home.arpa`, private
addresses, and the domains given with `-domain` when the authority is
created.

## off, behind a proxy

When a load balancer or a reverse proxy terminates TLS, the server
cannot see the client's address or whether the request was HTTPS
without the proxy's headers, and it must not trust anyone else's. So
`off` outside `dev` needs `server.trusted-proxies`:

```text
server: server.tls.mode off outside the dev profile needs server.trusted-proxies, the address ranges of the proxy that terminates TLS
```

```yaml
server:
  tls:
    mode: "off"
  trusted-proxies: [10.0.0.0/8]
  proxy-headers: x-forwarded # or forwarded (RFC 7239), or none
```

Only the proxies in those ranges may set the forwarding headers, and
only the one format chosen is read. `server.proxy-protocol: true`
expects a PROXY protocol header on every connection instead.

## HSTS

Over TLS, or behind a trusted proxy that says the request was HTTPS,
responses carry `Strict-Transport-Security: max-age=31536000`: browsers
then refuse plain HTTP to the site for a year. It is never sent for
`localhost` or an IP address. `security.hsts.include-subdomains` and
`preload` extend it; see [Security defaults](./security).
