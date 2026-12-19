# Audit

`tenon audit` checks an application before it ships. `tenon release`
runs it first, `tenon ci` before it builds; run it yourself, or from the Audit page of
the [Dev UI](./dev-ui).

```sh
go tool tenon audit --offline
```

| Check | Looks for |
| --- | --- |
| `base` | every package of the module loads and type-checks |
| `rules` | Tenon's security rules in your code, below |
| `vulns` | known vulnerabilities, with govulncheck: all are reported; by default only those your code reaches block |
| `assets` | the front-end files embedded in your modules (htmx and its extensions, recorded in `assets.lock`) against the OSV database |
| `secrets` | keys, tokens and passwords in the files tracked by git |
| `licenses` | the licences of your dependencies |
| `doctor` | the production configuration, as `tenon doctor` |

Here offline, without govulncheck and OSV. A blocking finding makes the command fail, so a CI stops there:

```text
FAIL  rules     token.go:9  weak-rand  math/rand/v2.IntN is predictable: use crypto/rand for newToken
warn  vulns     skipped  not checked: --offline
warn  assets    skipped  not checked against OSV: --offline
audit: 1 blocking, 2 warnings, 0 exceptions
tenon: audit: 1 blocking findings
```

## The rules

| Rule | Finds |
| --- | --- |
| `sql-concat` | a query built at run time instead of `?` arguments |
| `tls-insecure` | `InsecureSkipVerify`, which turns off the check of a server's certificate |
| `weak-rand` | `math/rand` for a token, key, password or anything named like a secret |
| `raw-html` | `template.HTML` (or `JS`, `URL`…) of a value that is not a constant: inserted without escaping |
| `server-timeouts` | an `http.Server` without `ReadHeaderTimeout`, or `http.ListenAndServe` |
| `method-by-name` | `reflect`'s `MethodByName`, which keeps every method in the binary |

The rules read the typed code: a `weak-rand` finding for
`rand.IntN` of `math/rand/v2` is fixed with `crypto/rand`, such as
`rand.Text()` for a token.

## Exceptions

When a finding of the rules is a legitimate case, say why at the end of
the line, or on the line before:

```go
//tenon:allow sql-concat the column comes from the fixed list above
q := "SELECT id, name FROM products ORDER BY " + column
```

The finding no longer blocks; the report lists it under `Exceptions`,
with your reason, and counts it. An exception without a reason, or for
a rule that does not exist, is itself a finding.

## Options

| Option | |
| --- | --- |
| `--offline` | skip govulncheck and OSV, which need the network (warnings) |
| `--format sarif` | the findings as SARIF 2.1.0, for the code scanning page of a forge |
| `--binary <file>` | re-audit a shipped binary for vulnerabilities, with govulncheck only |

In `tenon.yaml`:

```yaml
audit:
  vulns:
    fail-on: reachable # or any, or never
  licenses:
    deny: [AGPL-3.0-only] # SPDX identifiers that block
  secrets:
    ignore: ["testdata/**"] # paths the secret scan skips
```
