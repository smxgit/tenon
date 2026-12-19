# Docs site PR 6: Tooling and Production guides — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The last guide groups of the docs site, EN and FR: Tooling (the `tenon` command, the Dev UI, continuous tests, modules with `tenon add`, `tenon audit`) and Production (build and release, containers, TLS and ACME, configuration and secrets in production, logs and health, supply chain and `tenon verify`); plus the fixes to the generated CLI reference found while preparing it.

**Architecture:** As PRs 3–5. Pages whose claims are runtime behaviour (health, logs, TLS modes, secrets, migrations on start) include a tested example under `site/code/examples/<topic>/` through `sitetest`. Pages about the command line show commands and their output; every command shown is run once by hand on a scratch app made with `tenon new app` (in the scratchpad, never in the repo) and the outputs are copied from that run. Sidebar groups "Tooling" / « Outillage » and "Production" after Features.

**Tech Stack:** VitePress 1.6, Go 1.27, templ, `starters/sqlite`.

**Spec:** `docs/superpowers/specs/2026-12-19-docs-site-design.md` (Guides: Tooling, Production; Reference: CLI help copied verbatim).

## Global Constraints

- Same as PR 4 and PR 5: stdlib-only root, compiled includes, EN and FR with the same includes, `rtk bypass gofmt -l .` empty, `go vet`, `go test`, `gen -check`, `npm run build` green; generated files from `site/code`.
- Neutral about the environment: a page never assumes a cloud, an orchestrator or a CI platform; Kubernetes, systemd and plain containers are shown as equals where a page shows a deployment.
- No container, registry or downloaded binary is run for this PR; `tenon release` and `tenon verify` are run locally without `--push`.

## Review Focus

1. A command, flag or output on a page that the current `tenon` does not have or print (copied from memory, not from a run).
2. Production defaults: TLS required outside `dev`, `off` needing `server.trusted-proxies`, management port on loopback by default, HSTS rules, the `.env` file read only in `dev`.
3. Secrets: where they come from (`TENON_` variables, secret directories, `$CREDENTIALS_DIRECTORY`, `/run/secrets`), that they never print (`tenon config`, logs).
4. Health and shutdown: `/livez` vs `/readyz`, readiness red while draining, the shutdown sequence and its keys.
5. Supply chain: what `tenon verify` checks and what it refuses to trust (a `tenon.pub` shipped with the release).

---

### Task 1: CLI reference fixes
- [ ] Tests first in `site/code/gen`: the CLI page has no `tenon: ` error line under a command's help; the `tenon version` section shows no version number taken from `site/code/go.mod`.
- [ ] Fix: `tenon cert -h` and `tenon gen -h` print their help and exit 0 (test in `cmd/tenon`, unset `TENON_TEST_*`); `gen` writes the `version` section as the command's purpose without its output. Regenerate; commit "site: CLI reference without error lines".

### Task 2: The `tenon` command and modules (`guide/cli.md`, `guide/modules.md`)
- [ ] `cli.md`: the commands by stage (create, develop, inspect, check, ship), each with one line and a link to the reference; `tenon routes`, `tenon config` (sources, masked secrets), `tenon openapi` shown with output from the scratch app.
- [ ] `modules.md`: `tenon add --list`, `--info`, what `tenon add` changes (wiring line, imports, commented keys, migrations for `jobs`/`sse-relay`), removing a module; the ErrorView ordering caveat until the framework fix lands.
- [ ] Commit "site: Tooling, the tenon command and modules".

### Task 3: Dev UI and continuous tests (`guide/dev-ui.md`, `guide/testing.md`)
- [ ] `dev-ui.md`: `tenon dev` (proxy address, rebuild, reload, build errors in the page, `-tailwind`, `TENON_EDITOR`), the Dev UI pages (routes, configuration, migrations, modules, tests and coverage, audit, mail, jobs), loopback only.
- [ ] `testing.md`, with `examples/testing`: testing an app with `tenon.Start`/`httptest`-style launch, `Drain` for jobs, affected tests run by `tenon dev`, `-test-race`, `-no-tests`. Tests pin what the page's example shows.
- [ ] Commit "site: Tooling, Dev UI and tests".

### Task 4: Audit (`guide/audit.md`)
- [ ] Rules, vulnerabilities, OSV for front-end assets, secrets, licences, doctor; `//tenon:allow <rule> <reason>`; `--offline`, `--format sarif`, `--binary`. Output from the scratch app, with one finding made on purpose and silenced.
- [ ] Commit "site: Tooling, audit".

### Task 5: Build, release and containers (`guide/build.md`, `guide/containers.md`)
- [ ] `build.md`: `tenon build` (static, stripped, reproducible, `--target`, `build.max-size`), `tenon.yaml` outputs, `tenon release` (archives, SHA256SUMS, image layout, packages, manifests, SBOMs, provenance), `tenon ci` and `tenon ci init`.
- [ ] `containers.md`: the image `tenon release` writes (no Dockerfile needed), the Dockerfile output for those who want one, running as non-root, probes on the management port, migrations with `TENON_MIGRATE=up` as a Job or `ExecStartPre`.
- [ ] Commit "site: Production, build, release and containers".

### Task 6: TLS, configuration and secrets in production (`guide/tls.md`, `guide/production-config.md`)
- [ ] Tests first (`examples/production`): outside `dev`, start fails without `server.tls.mode`; `off` without `server.trusted-proxies` fails; `files` mode serves TLS with a generated certificate; a secret from a secret directory is used and printed masked by the configuration listing.
- [ ] `tls.md`: modes `acme`, `files`, `local` (`tenon cert install`), `off` behind a proxy; ACME keys, challenges, staging, shared `store-dir`; HSTS.
- [ ] `production-config.md`: profiles, `TENON_` variables, secret directories, `tenon doctor`, `.env` in `dev` only.
- [ ] Commit "site: Production, TLS and configuration".

### Task 7: Logs, health and supply chain (`guide/observability.md`, `guide/supply-chain.md`)
- [ ] Tests first: `/livez` and `/readyz` on the management port with a failing health check making `/readyz` 503; a JSON log line carries `request_id`; `X-Request-ID` echoed.
- [ ] `observability.md`: log keys, request id and `traceparent`, health checks (`HealthChecker`), shutdown sequence and keys.
- [ ] `supply-chain.md`: `tenon keys generate|rotate`, signing in `tenon.yaml`, `tenon verify` on a local release (output from a run), `--image`, what is never trusted.
- [ ] Commit "site: Production, logs, health and supply chain".

### Task 8: Verification and PR
- [ ] Full checks, push, green CI, final review (Fable) with this Review Focus, one fix pass, delete the workspace, PR to `main`.
