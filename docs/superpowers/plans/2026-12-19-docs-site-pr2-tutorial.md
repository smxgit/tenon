# Documentation site, PR 2: the tutorial — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A ten-step tutorial, in English and French, that builds a small shared bookshelf with Tenon; the code of every step compiles and is tested in `site/code`.

**Architecture:** Each step is a complete copy of the application in `site/code/tutorial/stepNN/` (package `main`), so a reader can compare their code with the full code of any step. The pages show regions of those files with `<<<` and the whole files in a `::: details` block; prose never holds a second copy of the code. A small test helper starts a step's `wire` with `tenon.RunContext`, and each step has a test that proves what its page says the reader sees. The generator gains a check that every file that changes between two steps is shown on the second step's page.

**Tech Stack:** VitePress 1.6.4 (from PR 1), Go 1.27, templ v0.3.1118, Tenon at `main` through `replace`, `starters/sqlite` through `replace`.

**Spec:** `docs/superpowers/specs/2026-12-19-docs-site-design.md` (Site map → Tutorial; Examples; Languages; Delivery, item 2).

## Global Constraints

- The root module stays stdlib-only: no `require`; `go list -m all` in the root prints only `github.com/smxgit/tenon`. External dependencies go in `site/code/go.mod` only.
- Audience: developers new to Go. A "Go corner" box (« Côté Go ») explains every Go notion the first time a step uses it.
- Code, identifiers and comments stay in English in both languages; prose is translated. French is correct and natural, with every accent.
- Every example is a region or a whole file of `site/code`; prose never holds a second copy of code.
- Generated files are committed: `*_templ.go` and `zz_tenon_gen.go`; checks prove they are up to date.
- Neutral about the environment: no OS, cloud, CI or container runtime is assumed; step 10 shows `docker` and `podman` alike.
- The site documents `main`; install stays `go install github.com/smxgit/tenon/cmd/tenon@main`.
- `site/code`: `go vet ./... && go test ./... && go run ./gen -check`; `site`: `npm run build` with no dead link.

## Review Focus

1. A reader who types each step's shown code on top of the previous step gets the step's full code: every file that differs between `stepNN-1` and `stepNN` is included on step NN's page (Task 1, `TestEveryChangeShown`).
2. Generated code in a step drifts from its sources: `tenon generate --check` and `templ generate` fail the suite (Task 1, `TestGenerated`; CI's existing `git status` check).
3. A step's test writes a database or an upload next to the source: tests use `t.TempDir()`, and the step's `.gitignore` covers `*.db` and the files directory (each step test).
4. A command on a page (`tenon new`, `go tool tenon dev`, `tenon generate`, `go test`, `tenon build`, `docker run`/`podman run`) fails as written: commands come from step files or are checked against the CLI reference (Task 5, Step 6, by hand in a clean GOPATH).
5. A French page links to an English URL or the reverse: links are relative, and the build's dead-link check covers both trees (each task's build step).

---

## The application

**Bookshelf**: people sign up, add books (title, author, year, an optional cover) and see each other's books appear without reloading. Entity, kept across steps:

```go
type Book struct {
	ID        int64     `json:"id" db:",pk"`
	Title     string    `json:"title"`
	Author    string    `json:"author"`
	Year      int       `json:"year"`
	Cover     string    `json:"cover,omitempty"`    // step 8: the file key
	AddedBy   string    `json:"added_by,omitempty"` // step 7: the user id
	CreatedAt time.Time `json:"created_at" db:",created"`
}
```

Steps 1–4 keep books in memory (`memoryShelf`, a slice behind a `sync.Mutex`); step 5 moves them to SQLite with a generated repository. Validation of the form (from step 4): `Title`, `Author`: `validate:"trim,required,max=200"`; `Year`: `validate:"min=1450,max=2100"`.

## File structure

```
site/code/tutorial/
  tutorialtest/tutorialtest.go     Start(t, wire, assets) → base URL; Get, Post helpers
  step01/ … step10/                each a full application (package main), with its own test
  generated_test.go                TestGenerated: tenon generate --check over every step
site/code/gen/
  tutorial.go, tutorial_test.go    TestEveryChangeShown
site/tutorial/
  index.md                         what we build, the ten steps, what you need
  01-create.md … 10-ship.md        one page per step
site/fr/tutorial/                  the same pages in French
site/.vitepress/config.ts          nav "Tutorial", sidebar for /tutorial/ and /fr/tutorial/
site/index.md, site/fr/index.md    the hero's "Tutorial" action
```

`site/code/go.mod` gains `github.com/smxgit/tenon/starters/sqlite v0.0.0` with `replace => ../../starters/sqlite` (Task 3).

## Page format (every step page)

1. **What we build** (two or three sentences, and the result in words).
2. **The code**, file by file: each change as a `<<< @/code/tutorial/stepNN/<file>#<region>` include (or the whole file when new), each preceded by one sentence saying where it goes.
3. **Try it**: what to run (`go tool tenon dev` is already running from step 1) and what the browser shows.
4. **Go corner** boxes where a Go notion appears for the first time.
5. **Full code of this step**: `::: details` with every file of `stepNN` that differs from step NN-1, whole.
6. Previous and next links come from VitePress's sidebar order.

---

### Task 1: Tutorial skeleton, checks, steps 1 and 2

**Files:**
- Create: `site/code/tutorial/tutorialtest/tutorialtest.go`, `site/code/tutorial/generated_test.go`
- Create: `site/code/tutorial/step01/` (the scaffold of `bookshelf`), `site/code/tutorial/step02/`
- Create: `site/code/gen/tutorial.go`, `site/code/gen/tutorial_test.go`
- Create: `site/tutorial/index.md`, `01-create.md`, `02-first-page.md`; `site/fr/tutorial/` same three
- Modify: `site/.vitepress/config.ts`, `site/index.md`, `site/fr/index.md`

**Interfaces:**
- Produces: `tutorialtest.Start(t testing.TB, wire func(*tenon.App) error, assets fs.FS, keys ...string) string` — runs `tenon.RunContext` on a free port with the `dev` profile, the embedded config overridden by `keys` (`"datasource.url=sqlite:" + path`), returns `http://127.0.0.1:<port>`; stops at test cleanup.
- Produces: `tutorialtest.Get(t, url string, header ...string) (status int, body string)`, `tutorialtest.Post(t, url string, form url.Values, header ...string) (status int, location, body string)` — no redirect following.
- Produces: `gen.TutorialChanges(code fs.FS) (map[string][]string, error)` — for each step `NN` ≥ 02, the files that differ from step NN-1 (added or changed; generated files `*_templ.go`, `zz_tenon_gen.go`, `go.sum` excluded).

- [ ] **Step 1: Write the failing tests**
  - `step01/snapshot_test.go` `TestStep01IsTheScaffold`: same as `TestHelloSnapshot` with `Module: "bookshelf"`, comparing with `step01/` itself (go.mod, go.sum skipped; `-update` rewrites).
  - `step02/step_test.go` `TestBookList`: `Start` the step; `GET /` → 200, body contains `<h1>Bookshelf</h1>`, `The Go Programming Language` and `Alan A. A. Donovan`; contains `<nav` (the layout).
  - `gen/tutorial_test.go` `TestEveryChangeShown`: for each step page `site/tutorial/NN-*.md` and each file of `TutorialChanges`, the page includes `@/code/tutorial/stepNN/<file>` at least once; a fake `fstest.MapFS` case where a page misses a changed file fails with the file's name.
  - `tutorial/generated_test.go` `TestGenerated` (skipped with `-short`): builds `cmd/tenon` to a temp dir and runs `tenon generate --check ./step*/...` from `site/code/tutorial`; exit 0.
- [ ] **Step 2: Run them**: `cd site/code && go test ./tutorial/... ./gen` — Expected: FAIL (packages and functions missing).
- [ ] **Step 3: Implement**: write `step01` with `tenon new app bookshelf --with templ` semantics through `scaffold.Write` (`-update`); `step02` = step01 plus `books.go` (`Book` with `ID`, `Title`, `Author`, `Year` only; `var sample = []Book{…}` with three books: *The Go Programming Language* (Donovan, Kernighan, 2015), *Learning Go* (Jon Bodner, 2024), *Concurrency in Go* (Katherine Cox-Buday, 2017)), `views.templ` with `layout` (header with `<nav>`: Bookshelf, Add a book — dead `href="/books/new"` until step 4 is fine in the app, not in the site) and `bookList(books []Book)`; `wire` keeps `a.Page("/", bookList(sample))` and drops the greet/API demo. Regions: `// #region` in `.go`, `// #region` inside templ code blocks too (templ keeps Go comments) — check the include renders; if not, ledger a ruling and include the whole templ file. `TutorialChanges` walks `tutorial/stepNN` pairs and compares bytes.
- [ ] **Step 4: Run them**: `go test ./tutorial/... ./gen` — Expected: PASS.
- [ ] **Step 5: Pages**: `site/tutorial/index.md` (what we build, a sketch of the final page in a text block, the ten steps as a list of links, what you need: Installation done); `01-create.md` (`tenon new app bookshelf --with templ`, `cd bookshelf`, `go tool tenon dev`, the files, from the step01 tree); `02-first-page.md` (a struct, a slice, a templ component with a `for`, the layout; Go corners: struct, slice literal, `for … range`). French translations. Sidebar for `/tutorial/` and `/fr/tutorial/` (Tutorial / Tutoriel, the ten steps titled as in the spec), nav item, hero action "Tutorial" / « Tutoriel ». Steps 3–10 are not linked yet.
- [ ] **Step 6: Check**: `cd site/code && go vet ./... && go test ./... && go run ./gen && go run ./gen -check`; `cd site && npm run build` — Expected: green, no dead link.
- [ ] **Step 7: Commit**: `site: the tutorial's skeleton, steps 1 and 2`.

### Task 2: Steps 3 and 4 (routes, typed handlers, a form)

**Files:** `site/code/tutorial/step03/`, `step04/`; `site/tutorial/03-routes.md`, `04-form.md`; French pages; sidebar.

**Interfaces:**
- Consumes: `tutorialtest.Start`, `Get`, `Post`.
- Produces (kept by later steps): `BookID struct{ ID int64 \`path:"id"\` }`; `BookInput struct{ Title, Author string; Year int }` with the form tags and the validation of "The application"; `memoryShelf` with `List() []Book`, `Get(id int64) (Book, bool)`, `Add(Book) Book`.

- [ ] **Step 1: Failing tests**
  - `step03` `TestBookPage`: `GET /books/1` → 200, body contains the first book's title and author; `GET /books/99` → 404; `GET /api/books` → 200, `Content-Type` starts with `application/json`, body decodes to 3 books.
  - `step04` `TestAddBook`: `POST /books` with `title=`, `author=Ann`, `year=2020` → 200 (form shown again), body contains `is required` next to the title field and keeps `Ann`; `POST /books` with `title=Dune`, `author=Frank Herbert`, `year=1965` → 303, `Location: /`; then `GET /` contains `Dune`. `year=1200` → error shown.
- [ ] **Step 2: Run**: `go test ./tutorial/step03 ./tutorial/step04` — Expected: FAIL.
- [ ] **Step 3: Implement**: step03 = step02 + a `//tenon:controller` `BookPages` with `//tenon:get /books/{id}` (returns `web.NotFound("no book with this id")` when missing) and `BookAPI` with `//tenon:get /api/books`, `a.Mount(...)`; `go tool tenon generate` (the reader's command; the test helper uses the built tool) writes `zz_tenon_gen.go`. step04 = step03 + `GET /books/new`, `POST /books` with `BookInput`; errors from `errors.AsType[*web.Error](err)` → `e.Fields` shown in the templ form; success → `web.Redirect("/")`.
- [ ] **Step 4: Run**: Expected: PASS; `TestGenerated` and `TestEveryChangeShown` pass once the pages exist.
- [ ] **Step 5: Pages**: `03-routes.md` (controller comments `//tenon:get`, path parameters, a JSON API next to the pages, 404; Go corners: methods and receivers, `(value, error)` returns, struct tags); `04-form.md` (the input struct, `validate`, showing errors, Post/Redirect/Get; Go corners: `errors.AsType`, maps). French.
- [ ] **Step 6: Check** (as Task 1, Step 6).
- [ ] **Step 7: Commit**: `site: tutorial steps 3 and 4`.

### Task 3: Steps 5 and 6 (database, htmx)

**Files:** `step05/`, `step06/` (each with `migrations/0001_books.up.sql`, `.down.sql`, `.gitignore` with `*.db`); `site/code/go.mod`; pages `05-database.md`, `06-htmx.md`; French.

**Interfaces:**
- Produces: `BookRepo` (`//tenon:repository books`, `data.CRUD[Book, int64]`, `FindAllByOrderByCreatedAtDesc(ctx) ([]Book, error)`); `config/application-dev.yaml` keys `datasource.url: "sqlite:bookshelf.db"` and `data.migrate-on-start: true`.

- [ ] **Step 1: Failing tests**
  - `step05` `TestBooksPersist`: `Start(t, wire, assets, "datasource.url=sqlite:"+filepath.Join(t.TempDir(), "b.db"))`; add `Dune` by POST; stop and `Start` again on the same file; `GET /` contains `Dune`; the empty shelf page says `No books yet`.
  - `step06` `TestAddWithHTMX`: POST `/books` with `HX-Request: true` and a valid book → 200, body is the new row (`<li`), not a page (no `<html`); invalid → the form fragment with the error, status 200; `POST /books/{id}/delete` with `HX-Request: true` → 200, empty body; then `GET /` lacks the book.
- [ ] **Step 2: Run** — Expected: FAIL.
- [ ] **Step 3: Implement**: step05 = step04 + `a.Database(sqlite.Driver())`, `a.Migrations(sub)`, the repository, store backed by it (in-memory shelf removed), dev config; step06 = step05 + `hx-post`/`hx-target`/`hx-swap="afterbegin"` on the form, `hx-post` + `hx-target="closest li"` + `hx-swap="outerHTML"` on a delete button, handlers that return the fragment under htmx (`web.IsHTMX(ctx)` or the API Tenon offers — read `web` first, ledger the name).
- [ ] **Step 4: Run** — Expected: PASS.
- [ ] **Step 5: Pages**: `05-database.md` (SQLite, a migration, `tenon migrate`, the repository from a method name, `go tool tenon generate`; Go corners: interfaces, generics in `data.CRUD[Book, int64]`, `context.Context`); `06-htmx.md` (attributes, a fragment, no JavaScript written). French.
- [ ] **Step 6: Check** — Expected: green.
- [ ] **Step 7: Commit**: `site: tutorial steps 5 and 6`.

### Task 4: Steps 7 and 8 (accounts, covers)

**Files:** `step07/`, `step08/` (migrations `0002_users`, `0003_book_owner`, `0004_cover`), pages `07-accounts.md`, `08-covers.md`; French.

**Interfaces:**
- Produces: `Users` with `Create(ctx, email, hash)`, `Account(ctx, login) (security.Account, error)` (implements `security.Accounts`); routes `GET/POST /signup`, `GET/POST /login` (public), `POST /logout`; `a.Access(security.LoggedIn())`; `Book.AddedBy`; step 8: `BookInput.Cover web.Upload` (form field `cover`, optional), `files.Module()` with the public zone, `Book.Cover`.

- [ ] **Step 1: Failing tests**
  - `step07` `TestAccounts`: `GET /` logged out → redirect to `/login` (or the status Tenon gives for `LoggedIn` on a page — read `security` first; the page states what the test pins); `POST /signup` (`email=ada@example.com`, `password` of 12 characters) → 303 and a session cookie; with the cookie `GET /` → 200, shows `ada@example.com`; a short password → error shown; `POST /logout` → then `GET /` logged out again.
  - `step08` `TestCover`: signed up; multipart POST `/books` with a small PNG in `cover` → 303; `GET /` has `<img` whose `src` is the store URL; `GET` that URL → 200, `Content-Type: image/png`; a text file as cover → error `must be an image` (or the files module's message, pinned by the test).
- [ ] **Step 2: Run** — Expected: FAIL.
- [ ] **Step 3: Implement**: follow `examples/crud` (`auth.go`, `users.go`) without TOTP and passkeys; `security.NewSQLStore(db)` for sessions; templ pages for sign-up and login. step08: `files.Module()` with its directory under the app (`files.dir` in dev config, `t.TempDir()` in the test), `.gitignore` gains it.
- [ ] **Step 4: Run** — Expected: PASS.
- [ ] **Step 5: Pages**: `07-accounts.md` (deny by default, sessions, password hashing and slowed logins — no claim beyond `security`'s behaviour; Go corner: implementing an interface without saying so); `08-covers.md` (multipart form, public and private zones, the file's type checked from its bytes). French.
- [ ] **Step 6: Check** — Expected: green.
- [ ] **Step 7: Commit**: `site: tutorial steps 7 and 8`.

### Task 5: Steps 9 and 10 (realtime, ship), final checks

**Files:** `step09/`, `step10/` (+ `tenon.yaml`, `config/application-prod.yaml` as the scaffold has it), pages `09-realtime.md`, `10-ship.md`; French; `site/tutorial/index.md` links all steps.

**Interfaces:**
- Produces: `sse.Module()`, a topic `sse.Topic("books")`, the list page subscribing with `hx-sse` (read `sse` and its PR-1 doc first; ledger the attribute names); step 10: `step_test.go` as the reader's own test file, `tenon.yaml` with an image output.

- [ ] **Step 1: Failing tests**
  - `step09` `TestNewBookEvent`: signed up as two users (two cookie jars); user B opens the SSE stream of the list page; user A adds `Dune`; within 5 s B's stream carries an event whose data contains `Dune` (the rendered row).
  - `step10` `TestBuild` (skipped with `-short`): runs the built `tenon build -dir <copy of step10> -out <tempdir>`; exit 0 and a binary exists under `<out>/<os>_<arch>/`. The reader-facing tests of step 10 (`main_test.go`: home page, add a book, API) pass under `go test ./...`.
- [ ] **Step 2: Run** — Expected: FAIL.
- [ ] **Step 3: Implement** step09 = step08 + `a.Add`/module of SSE, publish after a successful add; step10 = step09 + tests written for the reader, `tenon.yaml` (image output, `build.max-size`), prod config notes.
- [ ] **Step 4: Run** — Expected: PASS.
- [ ] **Step 5: Pages**: `09-realtime.md` (SSE, a topic, `hx-sse`; one instance, with a pointer to the relay for several); `10-ship.md` (`go test ./...`, `tenon build`, `tenon release`, running the image with `docker run` or `podman run`, TLS and secrets in production: `server.tls.mode`, `TENON_DATASOURCE_URL`, pointers to the guides to come). French. Index links all steps.
- [ ] **Step 6: Reader path by hand**: in a clean GOPATH with an isolated `GOBIN`, `go install …@main`, `tenon new app bookshelf --with templ`, then copy step10's files over it and run `go tool tenon generate`, `go test ./...`, `go tool tenon dev` → the list page answers. Ledger the result.
- [ ] **Step 7: Full verification**: root `go build ./... && go vet ./... && go list -m all` (only the root), `site/code` checks, `npm run build`, CI run green on the branch push.
- [ ] **Step 8: Commit**: `site: tutorial steps 9 and 10`.
