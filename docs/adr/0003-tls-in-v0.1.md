# 0003. TLS in v0.1

Date: 2026-12-05
Status: accepted

## Context

Tenon is secure by default, HTTPS included, but the ACME client is scheduled
for v0.3. v0.1 still needs a server that can run as a single binary, in a
container and on Kubernetes.

## Decision

- v0.1 implements two TLS modes: `files` (certificate and key provided, TLS 1.2
  minimum) and `off`.
- Without `server.tls.mode`, startup fails, except when the `dev` profile is
  active: the server then listens over HTTP on `localhost` only and logs a
  warning.
- `off` outside `dev` requires `server.trusted-proxies`, because it means a
  proxy or load balancer terminates TLS.
- Hot reload of `files` certificates and the `acme` and `local` modes arrive in
  v0.3.

## Consequences

- Plain HTTP is never the silent default, even before ACME exists.
- Deployments behind a proxy write one explicit line of configuration.
