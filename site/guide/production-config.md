# Configuration and secrets in production

The same binary runs everywhere; what changes is its configuration.
[Configuration](./configuration) explains the sources; this page is the
checklist for a production.

## The profile

`TENON_PROFILE=prod` (the image sets it) adds `config/application-prod.yaml`
on top of `application.yaml`. Keep there what is the same for every
production: TLS, addresses, log level.

<<< @/code/examples/production/config/application-prod.yaml#prod{yaml}

What changes between two productions (a database address, a domain)
comes from the environment, and secrets from secret files.

## Environment variables

Every key has its variable: `TENON_` and the key in capitals, dots and
dashes as `_`. `server.tls.cert-file` is `TENON_SERVER_TLS_CERT_FILE`.
A `TENON_` variable that matches no key stops the start, so a typo
never goes unnoticed:

```text
env TENON_SHOP_TYPO: no configuration key matches this variable
```

The `.env` file is read under the `dev` profile only: never in a
production.

## Secrets

<<< @/code/examples/production/main.go#config

A `config.Secret` is printed, logged and encoded as `******`, here in
the JSON log of the start:

```json
{"level":"INFO","msg":"shop configured","shop":{"Currency":"EUR","WebhookKey":"******"}}
```

Give it as a file named after its key, `shop.webhook-key`, in
`/run/secrets` (Docker and Kubernetes secrets) or
`$CREDENTIALS_DIRECTORY` (systemd's `LoadCredential=`); a trailing
newline is removed. An environment variable works too, but stays
visible to anyone who can read the process's environment.

## Check before deploying

`tenon doctor` runs the application's wiring with the `prod` profile
and checks what a production needs:

```sh
go tool tenon doctor
```

```text
ok    go 1.27.5 (go.mod: go 1.27)
ok    profiles prod
ok    server.tls.mode off, 3 trusted proxies
ok    CSRF protection on
info  provided at deploy time: datasource.url
```

A required key with no value is listed as provided at deploy time
instead of failing. `tenon audit` runs it too. `tenon config -profile
prod` shows each value and where it comes from, secrets masked; it runs
the sources with `go run`, so use it where the sources are, with the
production's variables and secret files.

## Full code

::: details main.go
<<< @/code/examples/production/main.go
:::
