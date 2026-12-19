# Docs site PR 3: Essentials and Go for Tenon. Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add the "Essentials" guide pages and the "Go for Tenon" pages, in English and French. Every example comes from compiled, tested code.

**Architecture:**
- Each Essentials page has a package `site/code/examples/<topic>/`. Its regions are included with `<<<`, and its tests prove what the page claims (status codes, headers, output).
- The Go for Tenon pages draw on `site/code/examples/gofor/<topic>/`, through `Example` functions or small tests.
- The test helper moves from `tutorial/tutorialtest` to `site/code/sitetest`, so the examples use it too.
- `TestGenerated` also covers `examples/`.
- The sidebar gains an "Essentials" group and a "Go for Tenon" group.

**Tech Stack:** VitePress 1.6, Go 1.27, templ, Tenon at `main`.

**Spec:** `docs/superpowers/specs/2026-12-19-docs-site-design.md` (site map: Guides/Essentials, Go for Tenon; Examples; Languages; Delivery step 3).

## Global Constraints

- Prose never holds a second copy of the code. Examples are regions of Go, templ or YAML files under `site/code`; only short one-liners may stay inline.
- Every claim about behavior has a test in the example's package: a status, a header, a body, or an error message.
- Code, identifiers and comments are in English in both languages; only the prose is translated. French pages translate in full, with no "not translated" notice.
- Every example uses templ, except the `html/template` page.
- Links are relative. The build's dead-link check passes in both trees.
- Root module: no change, apart from a bug found while writing, which goes to the framework later and is not fixed here.
- Commands: `cd site/code && go vet ./... && go test -count=1 ./... && go run ./gen -check`, then `cd site && npm run build`.

## Review Focus

1. **A claim the code contradicts.** A page states a status, a header or a default that Tenon does not produce. Each page's claims are pinned by a test in its package.
2. **A security default described wrongly.** For example, internal errors leaking, a route without an access rule, or a body limit. The errors and routing tests assert the real behavior.
3. **The configuration precedence order.** Flags, env, `.env`, profile files, secrets. The configuration test sets one key in several sources and asserts which one wins.
4. **A French page that drifts from the English one** (a missing include or a different claim). The includes are checked by `PartialStarts`-style parity in the gen test, extended to the guide pages.
5. **Generated code that drifts in `examples/`.** `TestGenerated` runs over `examples/` too.

---

### Task 1: Shared helpers, sidebar, and the app and configuration pages

**Files:**
- Move: `site/code/tutorial/tutorialtest/` to `site/code/sitetest/`. Update the imports in `tutorial/step*/step_test.go`.
- Move: `site/code/tutorial/generated_test.go` to `site/code/generated_test.go` (package `code`, in its own folder `site/code/checks/`). It runs `tenon generate --check` over `tutorial/step*` and `examples/...` dirs that hold a `zz_tenon_gen.go` or Bind inputs.
- Modify: `site/.vitepress/config.ts`. Add the sidebar groups "Essentials" (`guide/app`, `guide/configuration`, `guide/routing`, `guide/pages`, `guide/json-api`, `guide/errors`, `guide/middleware`, `guide/html-template`) and "Go for Tenon" (`go/modules`, `go/errors`, `go/context`, `go/interfaces`, `go/generics`, `go/struct-tags`, `go/tests`), with en and fr labels.
- Create: `site/code/examples/app/` and `site/guide/app.md`, `site/fr/guide/app.md`. The page covers:
  - `tenon.Run` and the wire function;
  - `a.Add` with `Start`/`Stop` (the order of start and stop);
  - `a.Provide`/`a.Need`;
  - `a.Install` of a module;
  - `a.OnShutdown`;
  - health: `/livez` and `/readyz` on the management port, with a component that implements `CheckHealth`.
- Create: `site/code/examples/configuration/` and `site/guide/configuration.md`, `site/fr/guide/configuration.md`. The page covers:
  - `application.yaml` and the profile files;
  - `TENON_PROFILE`, env variables (`TENON_` with relaxed binding), `--key=value` flags, `.env` in dev, secret directories;
  - `${VAR:default}` interpolation;
  - `config.Bind[T]` with `cfg`, `default` and `validate:"required"`;
  - `config.Secret[T]`, which prints `******`;
  - unknown keys, which fail the start;
  - `tenon config`.

**Tests:**
- `TestStartStopOrder`: components start in order and stop in reverse.
- `TestNeedMissing`: the start fails with the missing type's name.
- `TestReadyz`: the check makes `/readyz` 503.
- `TestPrecedence`: one key from YAML, profile, env and flag; the flag wins, then env, then profile.
- `TestBindDefaultsAndRequired`.
- `TestSecretHidden`: `fmt` and `slog` print `******`.
- `TestUnknownKey`: the start fails, naming the key and the file.

Read `config` and `app` first, and assert what they do. The tests must fail when an expectation is wrong, so run each test against a deliberately wrong expectation once.

- [ ] Write the example packages and their tests. Run them, and read the failures until each claim is the real behavior.
- [ ] Write the EN pages, then the FR pages.
- [ ] Run vet, tests, gen -check and the build.
- [ ] Commit "site: Essentials, the app and configuration".

### Task 2: Routing, pages and htmx, JSON APIs

**Files:** `site/code/examples/{routing,pages,jsonapi}/` and `site/guide/{routing,pages,json-api}.md` (EN and FR).

- **routing:**
  - `a.GET` and `a.POST` with an input struct, using `path`, `query` and `form` tags and the generated `Bind`;
  - `web.NoInput`;
  - controllers with `//tenon:get` and `//tenon:post` comments, and `a.Mount`;
  - `a.Group` with a prefix and options;
  - `web.Public()` and `web.Require`;
  - the default rule of `a.Access`. A route without a rule panics at startup when no `Access` is set; check this in the code.
  - Tests: path and query binding, the 404 for a wrong int, the 405 for a wrong method, and the group prefix.
- **pages:**
  - `a.Page`, `a.Layout`, a templ component with its parameters;
  - `web.IsHTMX`, with the fragment alone for htmx (`Vary: HX-Request`);
  - `web.Redirect` (303, or `HX-Redirect` under htmx);
  - `web.Trigger`, `web.Retarget`, `web.WithStatus`;
  - `a.Static` and `web.Asset`, with fingerprinted URLs and their cache header;
  - `web.Head()`.
  - Tests: the layout around a normal request, the fragment and `Vary` under htmx, the redirect in both forms, the `HX-Trigger` header, and an asset URL with its immutable cache.
- **jsonapi:**
  - a handler returning a struct gives JSON;
  - `web.Created[T]` gives 201 with `Location`;
  - `web.NoContent` gives 204;
  - JSON input with unknown fields refused;
  - the body limit gives 413;
  - errors as `application/problem+json`;
  - OpenAPI on the management port (find the path in the code).
  - Tests for each of those.
- [ ] Examples and tests, then pages EN and FR, then the checks, then commit "site: Essentials, routing, pages and JSON APIs".

### Task 3: Errors, middleware, html/template

**Files:** `site/code/examples/{errors,middleware,htmltemplate}/` and `site/guide/{errors,middleware,html-template}.md` (EN and FR).

- **errors:**
  - `web.NotFound`, `web.Invalid` (fields), `web.Forbidden`, `web.Conflict`, `web.NewError`;
  - another error gives a 500 with a generic message, logged with the request id;
  - `web.ErrorView` per route or controller;
  - the default error view;
  - problem+json for API routes.
  - Tests: status and body for each case, no internal text in the body, and the request id in the log.
- **middleware:**
  - `a.Use` with a plain `func(http.Handler) http.Handler` (for example, a header);
  - an option on a group;
  - `web.ETag()` and `web.CacheControl(...)`;
  - the order of middlewares.
  - Tests: the header is present, a 304 on `If-None-Match`, and the order.
- **html-template:**
  - `web.Template` and `web.TemplateLayout` with `embed`;
  - escaping.
  - Tests: the rendered page, the layout, and `<script>` escaped.
- [ ] Examples and tests, then pages EN and FR, then the checks, then commit "site: Essentials, errors, middleware and html/template".

### Task 4: Go for Tenon

**Files:** `site/code/examples/gofor/{modules,errors,context,interfaces,generics,tags,tests}/` and `site/go/{modules,errors,context,interfaces,generics,struct-tags,tests}.md` (EN and FR). Each page is short: the notion, one or two examples with an `// Output:` block, then a "Where Tenon uses it" section that links to the guide pages.

- [ ] Examples (`Example` functions with Output), then pages EN and FR.
- [ ] Link the tutorial's "Go corner" boxes and the guide pages to these pages where a notion first appears.
- [ ] Checks, then commit "site: Go for Tenon".

### Task 5: Verification and PR

- [ ] Full checks:
  - at the root: `go build ./... && go vet ./...` and `go list -m all`;
  - the site checks;
  - `npm run build`;
  - CI green on the pushed branch.
- [ ] Final review by a fresh reviewer, one fix pass, then open a PR whose body lists the rulings and the deferred minors. The PR is based on `docs-tutorial` until #39 is merged, then on `main`.
