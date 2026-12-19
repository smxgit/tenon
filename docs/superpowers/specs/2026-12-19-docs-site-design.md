# Documentation site — design

## Intent

Tenon has a README (EN/FR), an architecture document in French, 25 ADRs,
a module catalog (`tenon add --info`) and godoc examples. That is enough
for someone who already writes Go and reads design documents. It is not
enough for the people Tenon must win for its v0.8 exit criterion (used
daily by several teams for a month): developers who **are new to Go**.

The user wants a documentation site in the spirit of react.dev and
vuejs.org: clean, clear, with many examples for each part, published on
GitHub Pages. The repository may later move to the user's Forgejo server,
so the site must be portable.

## Readers

A developer who knows the web (HTML, HTTP, forms, a database) and maybe
another framework, but **has not written Go before**. They should be able
to install Go and Tenon, build a small real application by following the
site, and then find any feature in a guide with a working example.

## Goals

- A tutorial that builds one small application step by step, from
  installing Go to deploying it.
- Guides by topic, each with several short examples that compile.
- Go notions explained where they appear ("Go corner" boxes: modules,
  packages, errors, `context.Context`, interfaces, generics, struct tags,
  tests), plus a short "Go for Tenon" section the boxes link to.
- Reference pages generated from the code: configuration keys with their
  defaults, modules of the catalog, CLI commands. They cannot drift.
- English and French. English is the source; French follows. A page not
  translated yet shows the English text with a notice.
- Published on GitHub Pages, as static HTML, so that it can move to a
  Forgejo server unchanged.

## Non-goals

- API reference written by hand: pkg.go.dev serves the godoc of the
  public repository; the site links to it.
- Versioned documentation (one site per release): the site documents
  `main` (user's decision). Until v0.8.0 is tagged, installation uses
  `go install github.com/smxgit/tenon/cmd/tenon@main` and new projects
  get a pseudo-version; the version to install is one setting of the
  site, changed the day v0.8.0 is tagged. Features newer than the latest
  release carry a "since vX.Y" badge, written by hand.
- Serving the site with Tenon itself: later, perhaps (approach C).
- A blog, a forum, analytics.

## Anti-goals

- An example that does not compile or no longer matches the API. Every
  Go example is a file that the test suite compiles.
- A notion of Go or of the web used without explanation on a page meant
  for beginners.
- Any change to the root module's dependencies: the site lives in its
  own folder with its own `package.json` and `go.mod`.
- Changing `docs/ARCHITECTURE.md`.

## Constraints

- The root module stays standard library only; the Go examples live in a
  separate module (`site/examples`, with a `replace` to the root), like
  the starters.
- The project rule says docs are in English: the French translation is
  the user's decision, as for `README.fr.md`.
- The repository has no CI on pull requests. Publishing needs one GitHub
  Actions workflow, run on pushes to `main` that touch `site/`.
- Node.js is needed to build the site only (VitePress), never to build
  or use Tenon.

## Approaches

- **A. VitePress** (chosen by the user). The tool behind vuejs.org: the
  same layout (sidebar, table of contents, dark mode), built-in locales
  and local search, and `<<< @/examples/....go#region` includes a region
  of a real file. Cost: Node.js to build the docs.
- **B. Hugo.** One Go binary, multilingual, no Node; documentation themes
  take more tuning, search needs another tool, the look is further from
  the sites the user named.
- **C. A generator in Go, served by Tenon.** No dependency and a showcase
  for the framework; search, navigation, theme and locales would all be
  written by hand, weeks not spent on content. Kept for later.

Hosting: GitHub Pages now. On Forgejo later, either a pages server next
to Forgejo (Codeberg's pages server, forge-pages, pageforge) fed by a
Forgejo Actions workflow, or the workflow copies the build to a web
server. Forgejo v17 has no built-in Pages (issue #2708, closed as out of
scope).

## Design

### Layout of the repository

```
site/
  package.json, package-lock.json      VitePress, pinned
  .vitepress/config.ts                 nav, sidebars, locales en and fr
  .vitepress/theme/                    the default theme, Tenon's logo and colours
  index.md                             home page (hero, features, a taste)
  guide/…, tutorial/…, go/…, reference/…   English pages
  fr/…                                 the same tree in French
  examples/                            Go module: every example, compiled by go vet and go test
  gen/                                 Go program: writes reference/*.md from the catalog and the CLI
.github/workflows/site.yml             build and deploy to GitHub Pages
```

### Site map

- **Home**: what Tenon is in one sentence, three to six feature cards,
  a short code taste, "Get started" and "Tutorial" buttons.
- **Getting started**: introduction (what, for whom, principles),
  installation (Go, the `tenon` command, an editor), quick start
  (`tenon new`, `tenon dev`, the Dev UI).
- **Tutorial**: one application built in about ten steps (proposal: a
  small shared bookshelf with accounts). Each step: what we build, the
  code to type, the result in the browser, a "Go corner" box where needed,
  and the full code at the end of the step.
  1. Create the project and run it.
  2. A first page and a layout (templ: the project is created with
     `tenon new app --with templ`).
  3. Routes and typed handlers.
  4. A form, validation, errors shown in the page.
  5. A database: migration, entity, generated repository.
  6. htmx: update part of a page.
  7. Accounts: sessions, login, access rules.
  8. Uploads (a book cover) and files.
  9. Realtime: other people see a new book appear.
  10. Tests, build, and deployment in a container.
- **Guides** (one page per topic, several examples each):
  - Essentials: the app and its wiring, configuration and profiles,
    routing and typed handlers, pages, layouts and htmx, JSON APIs and
    OpenAPI, errors, middleware.
  - Security: secure defaults (CSP, headers, CSRF), sessions, password
    login, TOTP, passkeys, access rules, rate limits.
  - Data: SQL and generated repositories, migrations, transactions,
    in-memory cache.
  - Features: uploads and files, mail, background jobs, realtime (SSE),
    compression and HTTP cache.
  - Tooling: the `tenon` command, the Dev UI, continuous tests,
    `tenon add`, `tenon audit`.
  - Production: build and release, containers, TLS and ACME, configuration
    and secrets in production, logs and health, supply chain (signatures,
    `tenon verify`).
- **Go for Tenon**: modules and packages, errors, `context.Context`,
  interfaces, generics, struct tags, tests. Short pages, each ending with
  where Tenon uses the notion.
- **Reference** (generated): configuration keys by module, with type,
  default and description; the module catalog; the CLI commands, each
  with its help text (`tenon <cmd> -h`) copied verbatim, so that
  `cmd/tenon` does not change for the site (builder's call). Links to
  pkg.go.dev for the API.

### Views

Pages and examples use **templ** (user's decision): errors show at
compile time with a line number, editors complete the code, and
`tenon new app --with templ` installs it as a Go tool with no extra step.
`html/template`, the default of `tenon new`, gets one guide page of its
own. `site/examples` depends on templ and commits the generated
`_templ.go` files; a test checks they are up to date.

### Examples

- Each example is a region of a Go file in `site/examples`, included with
  VitePress's `<<<` syntax; prose never holds a second copy of the code.
- Examples that need generated code (`Bind`, repositories) commit the
  generated `zz_tenon_gen.go`; a test checks it is up to date, as the
  root module does.
- `go vet ./... && go test ./...` in `site/examples` is part of the
  project's commands; examples with output (`Example` functions or small
  `httptest` checks) prove what the page says.
- Shell sessions and configuration (`application.yaml`) also come from
  files where a test can check them; short one-liners may stay inline.

### Languages

- VitePress locales: English at `/`, French at `/fr/`, a switcher in the
  navigation.
- A page missing in `fr/` is produced at build time from the English page
  with a notice ("This page is not translated yet").
- Code, identifiers and comments in examples stay in English in both
  languages; the prose around them is translated.

### Publishing

- The repository uses the SHA-256 object format and has never run a
  workflow: if `actions/checkout` fails on it, the workflow clones with
  `git clone` itself (builder's call, checked at the first publication).
  The Pages source must be set to "GitHub Actions" in the repository's
  settings, by the user or with their agreement.
- The workflow builds on pushes to `main` that touch `site/`, and can be
  run by hand; it runs the examples' tests, the reference generator (and
  fails if the committed reference differs), `vitepress build`, then
  deploys with GitHub's Pages actions.
- The site's base path is `/tenon/` (`https://smxgit.github.io/tenon/`).
  It is one setting, so a custom domain or the Forgejo pages server only
  changes it.
- The README links to the site.

### Delivery in pull requests

1. Skeleton: VitePress, theme, home, the publishing workflow, the
   examples module with its test, the reference generator, Getting
   started in EN and FR.
2. The tutorial, EN and FR, with its application compiled in
   `site/examples`.
3. Essentials and Go for Tenon, EN and FR.
4. Security, Data, Features, Tooling and Production, EN; French as it
   follows (the build fills missing pages).

## Left to the builder

- Adding the examples' test command to the project commands of
  `CLAUDE.md`, as for the starters (builder's call).

- The colours and fonts of the theme, from `docs/assets/logo.svg`.
- The exact split of pages within each guide.
- The tutorial application's details, within the ten steps above.
- How the reference generator reads the catalog (it may import
  `internal/catalog`, as its module path is under the root's).
