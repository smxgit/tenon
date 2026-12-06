# Tenon

Tenon is a Go web framework for HTML apps (templ + htmx + Tailwind) and JSON APIs.
The full design lives in `docs/ARCHITECTURE.md`. Read the relevant section before
starting any task, and never change that file unless asked.

## Non-negotiable rules

- Go 1.27 minimum (generic methods, `encoding/json/v2`, `uuid`, `crypto/mldsa`).
- The root module has **no `require`**: standard library only. Any external
  dependency goes in `starters/<name>/` with its own `go.mod`.
- No reflection on the request path. Reflection is allowed at startup only.
  Never call methods by computed name (`reflect.Value.MethodByName`, dynamic
  `Method(i)`): it disables the linker's dead code elimination.
- No magic: explicit wiring in `main`, generated code is readable and committed.
- Everything stays a plain `http.Handler`, compatible with `net/http`.
- Secure by default. Turning a protection off must be an explicit, visible option.
- Neutral about the environment: never assume a proxy, cloud, orchestrator,
  CI platform or OS.
- Keep the public API small; everything else goes in `internal/`.
- All code, identifiers, comments, commit messages and docs are in English.

## Commands

- Build and check: `go build ./... && go vet ./...`
- Tests: `go test -race ./...`
- Benchmarks: `go test -run='^$' -bench=. -benchmem ./...`
- Zero-dependency check: `go list -m all` in the root module prints only the module itself.
- Starters and `examples/crud` are separate modules: run vet and tests in each
  (`for m in starters/* examples/crud; do (cd $m && go test -race ./...); done`).
- SQL tests: `compose.yaml` (the user starts it), then `TENON_TEST_PG_URL` and
  `TENON_TEST_MYSQL_URL`; the example takes `TENON_TEST_DB=sqlite|pg|mysql`.
  Registry tests (`internal/oci`, `tenon release --push`) take
  `TENON_TEST_REGISTRY=127.0.0.1:55000`.
  Unset them for `cmd/tenon` and `internal/devrun`: the apps they run refuse
  unknown `TENON_` variables. `internal/scaffold` uses them for `gen resource`.
- Vulnerabilities: `go run golang.org/x/vuln/cmd/govulncheck@latest ./...`

## How to work

- Follow the roadmap in `docs/ARCHITECTURE.md`, one phase at a time.
  Current phase: **v0.7 Audit and supply chain** (`tenon audit`, SBOM,
  provenance, signatures, `tenon verify`); exit criterion: a release
  verifiable end-to-end with `tenon verify`. Design:
  `docs/superpowers/specs/2026-12-06-v0.7-audit-supply-chain-design.md`;
  PR 1 (`tenon audit`, `tenon doctor`, ADR 0017) is merged; PR 2 (SBOM
  and provenance, `internal/sbom`, OCI referrers) is merged; PR 3
  (`internal/sign`, `tenon keys`, signed releases, `tenon verify`,
  ADR 0018) is merged; PR 4 (`.vulns` summaries, `tenon audit
  --binary`, scheduled audit, tag-only signing key) is written; then the
  exit criterion on `tenon-demo` and the v0.7.0 tags. Tenon's own
  code passes its audit rules (`TestRulesOnTenon`): a legitimate case gets
  `//tenon:allow <rule> <reason>`. v0.6.0 is tagged and
  published (design in
  `docs/superpowers/specs/2026-12-06-v0.6-build-distribution-design.md`,
  ADRs 0014–0016). On every release tag, also tag
  `starters/{argon2,sqlite,pg,mysql}` with the same version.
- Small increments: one package at a time, each with tests.
- Parsers (YAML subset, binders, cookies, headers) get fuzz tests.
- Every exported identifier has a godoc comment; add `Example` tests for key APIs.
- Before declaring a task done: build, vet and tests are green.
- A structural decision gets an ADR in `docs/adr/NNNN-title.md`.
