# 0017 — The audit engine

## Status

Accepted.

## Context

A release should only ship after a check that no one has to remember to
run (design:
`docs/superpowers/specs/2026-12-06-v0.7-audit-supply-chain-design.md`).
The check must work the same on every forge. The root module has no
dependency, so `golang.org/x/tools/go/analysis` and `go/packages` cannot
be used. The check must also run without network when the user asks.

## Decision

- **`tenon audit` is one command with seven checks:**
  - base: `go mod verify`, and `go list -mod=readonly`;
  - Tenon's rules;
  - govulncheck;
  - the front-end assets of `assets.lock`, checked against OSV;
  - committed secrets;
  - licences;
  - `tenon doctor --profile prod`.

  Every check runs even when an earlier one fails. The report is printed
  as text, and is also written as SARIF 2.1.0 with one run per check, so
  that code scanning closes the alerts of a check that now passes. The
  audit fails when a finding blocks and no exception covers it.
- **The rules run on typed syntax trees without `go/packages`.**
  `go list -export -deps -json` gives the compiler's export data of every
  dependency. The main module's packages are parsed and checked with
  `go/types`, using `importer.ForCompiler(fset, "gc", lookup)` over those
  files. A package that does not type-check is a blocking base finding,
  and the other packages are still checked.
- **There are six rules, by rule ID.**
  - `sql-concat`: the parameter named `query` of `database/sql` and of
    Tenon's `data` gets a value that is not a constant expression.
    - The parameter is matched by name, so the rule covers `data.All` as
      well as `(*sql.DB).Query`.
    - Concatenating constants is fine, and so is `fmt.Sprintf` of
      constants.
    - `data.InList` counts as constant when its column is constant: it
      only adds `?` placeholders.
    - The rule does not apply inside `data`, the query layer itself,
      which passes queries through and runs migration files.
  - `tls-insecure`, `weak-rand`, `raw-html`, `server-timeouts` and
    `method-by-name`, as the design describes.
- **Exceptions are written in the code.**
  - `//tenon:allow <rule> <reason>` covers its own line and the next
    line.
  - An exception without a reason, or naming an unknown rule, blocks.
  - Exceptions are listed in the report and marked as suppressions in
    the SARIF file.
  - Tenon's own code passes its rules, generated code included: a test
    checks this.
- **Vulnerabilities come from govulncheck**, pinned to
  `golang.org/x/vuln/cmd/govulncheck@v1.10.0` and run with `go run`, so
  the root module gains no `require`.
  - `audit.vulns.fail-on` is `reachable` by default: only a vulnerable
    function that the code reaches blocks. The other values are `any`
    and `never`.
  - `audit.vulns.db` points govulncheck at a mirror.
  - `--offline` turns the govulncheck and OSV checks into warnings.
- **Secrets are detected by known token formats only**, never by guessing
  from entropy. The finding names the kind of secret, never its value.
  - The scan covers the files `git ls-files` lists.
  - Files over 5 MiB and binary files are skipped and counted.
  - `tenon release` also scans the binaries it puts in its image layer,
    before the image is pushed. In a binary, strings are stored end to
    end, so the formats are matched without word boundaries.
- **Licences are recognized by phrases of their SPDX texts**, compared
  after normalization (lower case, punctuation removed), instead of
  embedding the whole texts.
  - A module blocks only when every licence it carries is denied, which
    allows dual licensing.
  - An unknown licence is a warning.
  - A module replaced by a local directory belongs to the project, so it
    is skipped.
- **`tenon doctor` reads the configuration the deployment will use.**
  - It runs the application with `TENON_INSPECT=doctor`.
  - Required values that are not set are not errors: the doctor lists
    them as provided at deploy time (`config.RequiredError`).
  - It fails on:
    - the `dev` profile;
    - a missing or `local` TLS mode;
    - TLS `off` without trusted proxies;
    - CSRF switched off.
  - It warns when the log level is debug.
- **The audit runs in two places.**
  - It is step 4 of `tenon ci`, whose report is
    `dist/reports/audit.sarif`. The GitHub workflow uploads it with
    `github/codeql-action/upload-sarif@v4`.
  - `tenon release` runs the audit first, unless `--skip-audit` is
    given, and then prints that the audit was skipped.

## Consequences

- An application that builds its queries in a helper must pass them as
  constants or write an exception. For the same reason, the generated
  `Exists` methods call `QueryRow` directly, without a helper.
- The audit fetches govulncheck through the module proxy the first time
  it runs, and needs the network for govulncheck and OSV, unless
  `--offline` is given.
- A secret format the scanner does not know goes unnoticed. The list of
  formats grows with the signing keys of PR 3.
