# Docs site PR 4: Security and Data guides — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The Security and Data guide groups of the docs site, EN and FR, each page built on a compiled, tested example.

**Architecture:** Same pattern as PR 3: one package per page under `site/code/examples/<topic>/`, code shown through `<<< @/code/...#region` includes, every behaviour a page states pinned by a test using `site/code/sitetest`. New sidebar groups "Security" / « Sécurité » and "Data" / « Données ».

**Tech Stack:** VitePress 1.6, Go 1.27, templ (only where a page needs a view), `starters/sqlite` (replaced in `site/code/go.mod`).

**Spec:** `docs/superpowers/specs/2026-12-19-docs-site-design.md` (Guides: Security, Data; delivery item 4).

## Global Constraints

- Root module stays stdlib-only; examples live in `site/code` (own module).
- Every code sample is a region of compiled code; no hand-written Go block longer than 5 lines on a page.
- Each page exists in EN and FR with the same includes (`gen.IncludeDrift`).
- `cd site/code && go vet ./... && go test ./... && go run ./gen -check`, `rtk bypass gofmt -l .` empty, `cd site && npm run build` green.
- Generated files (`zz_tenon_gen.go`, `*_templ.go`) are generated from `site/code`.
- Delivery split (builder's call, spec item 4): this PR covers Security and Data; Features, Tooling and Production follow in PR 5 and PR 6.

## Review Focus

1. A security default stated wrongly: headers and CSP values, CSRF refusal conditions (method, origin), session cookie name and flags, idle/absolute timeouts, password limits, limiter defaults.
2. A login flow shown that leaks whether an account exists (messages, statuses, timing claims).
3. TOTP and passkey pages promising more than the server API does (the browser half of passkeys is the reader's).
4. A repository method name the generator refuses, or a page claim about derived queries the generator does not implement.
5. Transactions: what `Tx` rolls back, nesting, `AfterCommit` timing, and migrations' order, `TENON_MIGRATE` modes.

---

### Task 1: Security defaults (`guide/security.md`)

**Files:** `site/code/examples/security/{main.go,views.templ,main_test.go,config/application.yaml}`; `site/guide/security.md`, `site/fr/guide/security.md`.

- [ ] Tests first: `TestHeaders` (CSP with a per-request nonce equal to `security.Nonce(ctx)` in the page, `X-Content-Type-Options`, `Referrer-Policy`, frame protection as Tenon sends them); `TestCrossOriginRefused` (POST with `Sec-Fetch-Site: cross-site` → refused with the status Tenon gives; same-origin passes; a trusted origin passes); `TestSessionCookie` (name, `HttpOnly`, `SameSite`, `Secure`/`__Host-` outside dev).
- [ ] Example and page: what is on by default, the CSP and `{nonce}`, inline script with `nonce`, `security.csp`/`hsts`/`csrf.trusted-origins` keys, sessions (`SessionOf`, `SetValue`/`GetValue`, timeouts, `a.SessionStore`), how to turn each off (explicit option).
- [ ] FR page; commit "site: Security, the defaults".

### Task 2: Login (`guide/authentication.md`)

**Files:** `site/code/examples/auth/...`; pages EN/FR.

- [ ] Tests first: `TestLoginWrongPassword` and `TestLoginUnknownAccount` give the same status and message; `TestLoginThrottled` (after the free failures, 429 with `Retry-After`); `TestHasherUpgrade` (`Hashers(new, old)` verifies an old hash and reports it should be re-hashed, as the API says); `TestTOTP` (`Code`/`Verify` with a fixed clock, replay of the same step refused via `lastStep`); `TestPasskeyOptions` (`BeginRegistration` returns options whose RP ID and challenge are set; ceremony finished only by a browser — not tested end to end).
- [ ] Page: `security.Auth` with an `Accounts`, `SetUser`/`Logout`, `PBKDF2` and `Hashers`, limiter defaults, TOTP enrolment (`NewTOTPSecret`, `URI`) and check, passkeys (server calls, the browser calls named, `RPID`/`Origins`).
- [ ] FR page; commit "site: Security, login, TOTP and passkeys".

### Task 3: Access rules and rate limits (`guide/access.md`)

- [ ] Tests first: `LoggedIn` → 401 for an API route and a redirect or 401 page for HTML as Tenon does; `Role("admin")` → 403; a custom `web.Rule`; a `security.Limiter` used in a handler → `web.TooManyRequests` with `Retry-After`.
- [ ] Page: `a.Access` default, per group/route/controller, `Public`, custom rules, `tenon routes` showing rules, limiter for any action.
- [ ] FR page; sidebar group "Security"; commit "site: Security, access rules and rate limits".

### Task 4: Database (`guide/database.md`)

**Files:** `site/code/examples/database/{main.go,repo.go,migrations/*.sql,main_test.go,zz_tenon_gen.go}`.

- [ ] Tests first (SQLite in a temp dir): migrations applied in order and `MigrationStatus`; generated `CRUD` (Insert sets key and `created`, `Update` with `version` → `ErrConflict` on a stale copy); two derived queries (`FindBy…OrderBy…Desc`, `CountBy…`/`ExistsBy…`) as the generator accepts them; `data.One`/`All` for hand-written SQL; `Tx` rolls back on error and `AfterCommit` runs only after commit; `Slice`/`Page` paging.
- [ ] Page: `a.Database(driver)`, `datasource.url`, migrations files and `TENON_MIGRATE`/`tenon migrate`, entities and `db` tags, repositories, hand-written SQL, transactions, pages, starters for pg/mysql.
- [ ] FR page; commit "site: Data, the database".

### Task 5: Cache (`guide/cache.md`)

- [ ] Tests first: `Get`/load once per key under concurrent callers; expiry with a fake clock if the API allows it, otherwise TTL documented from the godoc; size bound.
- [ ] Page and FR page; sidebar group "Data"; commit "site: Data, the in-memory cache".

### Task 6: Verification and PR

- [ ] Full checks (Global Constraints), push, green CI, final review (Fable) with this Review Focus, one fix pass, delete the workspace, PR to `main`.
