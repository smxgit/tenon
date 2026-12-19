# Framework fixes found while writing the docs — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fix the defects of Tenon found while writing the documentation site (PRs #38–#43), each with a test that fails first.

**Architecture:** One task per defect, in the package that owns it; no new public API except `config.Options.DotEnvFS`.

**Tech Stack:** Go 1.27, standard library only in the root module.

**Spec:** the defects as recorded in the docs PRs (#41–#43 bodies) and `docs/ARCHITECTURE.md` (configuration sources: `.env` read under `dev`; secure defaults; `tenon add` wiring). No separate design: each fix restores documented behaviour.

## Global Constraints

- Root module stdlib only; no reflection on the request path; every exported identifier documented.
- `go build ./... && go vet ./... && go test -race ./...` green; `cmd/tenon` and `internal/devrun` tests with the `TENON_TEST_*` variables unset.
- `site/code`: `go run ./gen -check` stays green (the generated reference changes with Task 5: regenerate).

## Review Focus

1. `tenon add` on a wiring function that has `a.Router().ErrorView(...)` after `a.Database(...)`, and one with no ErrorView: the line lands after both, and nothing else moves.
2. `.env` under `tenon.Embed`: read from the working directory in `dev` only, never in `prod`; `WithConfig` given after `Embed` keeps working.
3. The default error view with and without a layout, for full-page and htmx requests; an ErrorView returning `web.Redirect` to a non-local URL is still refused.
4. Inspection commands with `TENON_PROFILE` set keep its value.
5. Generated manifests: the grace period matches the scaffolded `application-prod.yaml`.

---

### Task 1: `tenon add` places its line after `ErrorView`
- [ ] Test in `internal/catalog/apply_test.go`: a wiring function with `a.Router().ErrorView(errorPage)` after `a.Layout(layout)`, then `tenon add` of an Install module, puts `a.Install(...)` after the ErrorView line; same with a Database module (`jobs`) when ErrorView comes after `a.Database`.
- [ ] Fix `insertionPoint` (and the After-Database placement): the insertion point is never before the end of a statement calling `<app>.Router().ErrorView`.

### Task 2: `.env` read from the working directory under `tenon.Embed`
- [ ] Test in `config`: `Options.DotEnvFS` is where `.env` files are read; nil means `FS`. Test in the root package: with `Embed` (config in the embedded FS) and the dev profile, a `.env` in the working directory sets a key; with `prod` it does not.
- [ ] Add `DotEnvFS fs.FS` to `config.Options`; `tenon.Embed` sets it to the working directory when unset.

### Task 3: error views
- [ ] Tests in `web`: with a layout, `DefaultErrorView`'s output inside the layout holds one `<html>`; without a layout, a full page as today; an ErrorView returning `web.Redirect("/login")` answers 303 `Location: /login` (HX-Redirect for htmx), and `web.Redirect("https://evil.example")` answers the plain error.
- [ ] Fix: the default view renders a fragment when a layout wraps it; `htmlErrors` honours a redirect view.

### Task 4: inspection commands default to the dev profile
- [ ] Test in `cmd/tenon`: `routes`, `config`, `openapi` without `-profile` and without `TENON_PROFILE` run with `dev`; with `TENON_PROFILE=prod` in the environment, `prod`.
- [ ] Fix the default and the help text.

### Task 5: configuration reference gaps
- [ ] Test in `internal/catalog` (or the gen test): `server.shutdown.drain-delay` and `server.shutdown.timeout` appear in the `server` module's keys; every key of `security` has a description.
- [ ] Add the config reference and the field comments; regenerate `site/` reference.

### Task 6: generated manifests
- [ ] Test in `internal/manifest` and `internal/pkg`: kustomize and helm set `TENON_MANAGEMENT_ADDR=:9090` for the probes and a grace period of at least drain-delay (5s) + 2 × timeout (30s); the systemd unit's `TimeoutStopSec` matches.
- [ ] Fix the templates.

### Task 7: `tenon add --info` keeps code blocks
- [ ] Test in `cmd/tenon` or `internal/catalog`: the info text of `jobs` keeps its example as indented code lines.
- [ ] Fix the text extraction.

### Task 8: Verification and PR
- [ ] Full checks (root, starters, examples/crud, site/code), push, final review (Fable) with this Review Focus, one fix pass, PR to `main`.
