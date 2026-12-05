# 0008 — Passkeys, ACME and local TLS

## Status

Accepted.

## Context

The second half of v0.3 adds passwordless login, certificates obtained
without a proxy, and HTTPS on a developer's machine. All three are
written on the standard library alone, so each choice also decides how
much protocol Tenon carries. The OWASP ZAP scan of the example, an exit
criterion of v0.3, also led to one change in `web`.

## Decision

- **Passkeys (WebAuthn Level 3).** Options and responses use the JSON
  forms of `PublicKeyCredential.parseCreationOptionsFromJSON` and
  `toJSON()`, so the browser script is a few lines and needs no inline
  code under the CSP. The ceremony (challenge, user) lives in the
  session, not in a separate store. Attestation is not requested
  (`none`): Tenon proves the user holds the key, not which device made
  it, which avoids a metadata service and its trust decisions.
  Discoverable credentials and user verification are required by
  default; `UserVerificationPreferred` relaxes the latter visibly. Keys:
  ES256, EdDSA, RS256. A sign counter that does not increase is refused
  (unless both are zero). CBOR is decoded by a strict internal decoder (`internal/cbor`) that
  refuses indefinite lengths, duplicate keys and trailing bytes.
  Response members the browser adds (`authenticatorAttachment`,
  `clientExtensionResults`...) are ignored, unlike the other request
  bodies, which refuse unknown members.
- **ACME client (RFC 8555)** in `acme`, with account keys in ES256, the
  TLS-ALPN-01 challenge by default (no port 80 needed) and HTTP-01 as an
  option. Renewal follows the CA's advice (ARI, RFC 9773) when it gives
  one, at two thirds of the lifetime otherwise, and passes `replaces`.
  Profiles are passed through. The health check fails only when the
  certificate is close to expiry, so a CA outage does not take an
  instance out of service. Certificates and the account key are kept in
  a `Store`; `DirStore` writes through `os.Root`.
- **Server modes.** `server.tls.mode` is `acme`, `files`, `local` or
  `off`. With `server.domains` set, `acme` is the default outside the
  dev profile; Let's Encrypt is the default directory and
  `letsencrypt-staging` an alias. A plain listener on `server.http-addr`
  answers HTTP-01 and redirects the known domains to https, 421 for any
  other host.
- **Local TLS** (`local` mode, `tenon cert`) uses a CA made on the
  machine whose certificate carries critical Name Constraints: only
  `localhost`, `.test`, `.internal`, `.lan`, `.home.arpa` and private
  addresses. Even if its key leaks, it cannot sign for a public name.
  `tenon cert install` prints the trust store commands for the
  operating system and asks before running them.
- **HSTS** is not sent for `localhost` or IP addresses, where it would
  pin a browser to https for every local project.
- **JSON responses escape `<`, `>` and `&`** (`jsontext.EscapeForHTML`).
  encoding/json v2 dropped this v1 default; ZAP found a note title sent
  back raw by the API. The response is not HTML, but a client that
  copies it into a page could otherwise be injected.

## Consequences

- Not done yet: a lock for several instances sharing one ACME store,
  encryption of the stored keys, the DNS-01 challenge (wildcards) and
  External Account Binding. They are additions to `acme`, not changes.
- Tests run against an in-process fake CA. The end-to-end check against
  Pebble and Let's Encrypt staging is `acme/integration_test.go`, run on
  demand with `TENON_ACME_DIRECTORY`.
- `examples/crud/zap/zap.yaml` is the scan of the exit criterion; it
  fails when the active scan finds an XSS.
