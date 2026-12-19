# Docs site PR 5: Features guides — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The Features guide group of the docs site, EN and FR: uploads and files, mail, background jobs, realtime (SSE), compression and HTTP cache.

**Architecture:** As PR 3 and PR 4: one package per page under `site/code/examples/<topic>/`, includes by region, every stated behaviour pinned by a `sitetest` test and checked to fail by mutation. Sidebar group "Features" / « Fonctionnalités » after Data.

**Tech Stack:** VitePress 1.6, Go 1.27, templ where a page needs a view, `starters/sqlite` for jobs.

**Spec:** `docs/superpowers/specs/2026-12-19-docs-site-design.md` (Guides: Features; delivery item 4, split into PRs 4–6).

## Global Constraints

- Same as PR 4: stdlib-only root, compiled includes, EN and FR with the same includes, `rtk bypass gofmt -l .` empty, `go vet`, `go test`, `gen -check`, `npm run build` green; generated files from `site/code`.

## Review Focus

1. Files: a type or header claim the store does not apply (refused types such as HTML/SVG, sandboxing CSP, `Content-Disposition`, immutable cache of the public zone, private downloads only through a handler); upload rules `maxsize`, `types`, `max`.
2. Mail: what dev mode captures versus sends; SMTP keys; template names (`subject`, `content`, blocks); a message sent inside a transaction that rolls back.
3. Jobs: at-least-once delivery, retries and backoff, `RetryIn`/`Cancel`, `Unique`, enqueue inside a transaction, schedules running once across instances.
4. Realtime: topics chosen by the server only, signal vs HTML events, the access rule of the stream route, several instances (Relay).
5. HTTP cache: which responses get compressed, ETag exclusions, `CacheControl` on errors, fingerprinted assets.

---

### Task 1: Uploads and files (`guide/files.md`)
- [ ] Tests first: upload accepted and served from the public URL with `immutable`; wrong type 422 and size over `maxsize` 422 (or 413, as Tenon answers); HTML/SVG content refused by the store; private file only through a handler that checks the user, with `attachment` and sandbox CSP; `Write` for a generated file; `Delete`.
- [ ] Page EN/FR; sidebar group; commit "site: Features, uploads and files".

### Task 2: Mail (`guide/mail.md`)
- [ ] Tests first: a template with `subject`/`content` and a `button` block renders into the captured message (use the Dev UI capture or the module's test hook, whichever the package offers); text part derived from HTML; `Send` without template.
- [ ] Page EN/FR; commit "site: Features, mail".

### Task 3: Background jobs (`guide/jobs.md`)
- [ ] Tests first (SQLite): enqueue from a handler, job runs; a failing job retried; `Unique` → `ErrDuplicate`; enqueue inside `db.Tx` that rolls back → no job; a schedule is defined (shown by the Jobs page or `Queue` API).
- [ ] Page EN/FR; commit "site: Features, background jobs".

### Task 4: Realtime (`guide/realtime.md`)
- [ ] Tests first: a stream route subscribed to a topic receives a published signal and an HTML event; another user's topic does not; the stream route's access rule applies.
- [ ] Page EN/FR; commit "site: Features, realtime".

### Task 5: Compression and HTTP cache (`guide/http-cache.md`)
- [ ] Tests first: a large text response compressed with `Accept-Encoding`, a small one not; `web.CacheControl` value on success and `no-store` on an error; `web.ETag` 304; fingerprinted asset `immutable`.
- [ ] Page EN/FR; commit "site: Features, compression and HTTP cache".

### Task 6: Verification and PR
- [ ] Full checks, push, green CI, final review (Fable) with this Review Focus, one fix pass, delete the workspace, PR to `main`.
