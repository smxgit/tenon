# Tenon

**English** · [Français](README.fr.md) ·
**[Documentation](https://smxgit.github.io/tenon/)**

Tenon is a Go web framework for HTML applications (htmx, `html/template`
or templ) and JSON APIs. Its core imports the Go standard library only,
and it runs the same way as a single binary, in a container or on
Kubernetes, behind a proxy or directly on the Internet.

> **Status:** pre-1.0, the API still moves. v0.5.1 is tagged; v0.6
> (build and distribution) is in progress. See the [roadmap](#roadmap).

## Principles

- **No dependency in the core.** The root `go.mod` has no `require`.
  Anything that needs a library (SQL drivers, templ, x/crypto) is a
  starter in `starters/`, with its own module.
- **Explicit wiring.** `main` reads top to bottom: no dependency
  injection, no annotations read at run time. Generated code is plain Go,
  committed and readable.
- **No reflection on the request path.** Types are handled by generics
  and by `tenon generate`; reflection is used at startup only.
- **Secure by default.** Turning a protection off is a visible
  configuration value.
- **Always an `http.Handler`.** Any `net/http` middleware works as is.
- **Neutral about the environment.** No proxy, cloud, orchestrator or OS
  is assumed.

## Requirements

Go 1.27 or later.

## A taste

A whole application is a `wire` function. Controllers declare their
routes next to their methods; the output type decides between HTML and
JSON.

```go
func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

func wire(a *tenon.App) error {
	a.Access(security.LoggedIn()) // deny by default
	db := a.Database(pg.Driver())  // from datasource.url, health-checked
	a.Migrations(migrations)       // embedded 0001_notes.up.sql...
	a.Mount(&NoteAPI{notes: NewNoteRepo(db)})
	return nil
}

// Note is a row of table notes, and the JSON of the API.
type Note struct {
	ID        uuid.UUID `json:"id" db:",pk"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at" db:",created"`
}

// NoteRepo is implemented by tenon generate, queries included.
//
//tenon:repository notes
type NoteRepo interface {
	data.CRUD[Note, uuid.UUID]
	FindByTitleContainingIgnoreCase(ctx context.Context, s string) ([]Note, error)
}

// NoteAPI is the JSON controller.
//
//tenon:controller /api/notes
type NoteAPI struct{ notes NoteRepo }

// NoteID is filled from the path by the generated Bind method.
type NoteID struct {
	ID uuid.UUID `path:"id"`
}

// Get returns one note.
//
//tenon:get /{id}
func (c *NoteAPI) Get(ctx context.Context, in NoteID) (Note, error) {
	return c.notes.FindByID(ctx, in.ID)
}
```

`tenon generate` writes the `Bind` and `Validate` methods of input
structs from their tags (`path`, `query`, `form`, `header`, `cookie`,
`json`, `default`, `validate`), JSON codecs for the types handlers
return, with their JSON Schemas, and the implementation of repository
interfaces, SQL included, into `zz_tenon_gen.go`: no reflection runs per
request. The OpenAPI 3.1 document of the JSON routes is built at
startup and served at `/openapi.json` on the management port.

`tenon routes`, `tenon openapi` and `tenon config` run the application's
wiring in an inspection mode (nothing starts, nothing listens) and print
its routes with their access rule and types, its OpenAPI document, or its
resolved configuration with the source of each value.

## Getting started

```sh
go install github.com/smxgit/tenon/cmd/tenon@latest
tenon new app myapp           # --with templ for templ views
cd myapp && tenon dev         # rebuild, restart and browser reload on save
```

With a database, `tenon gen resource` writes a table's migration, entity,
repository, JSON API, HTML pages and tests, then prints the line that
mounts them:

```sh
tenon new app blog --db sqlite   # or pg, mysql
cd blog
go tool tenon gen resource Post title:string body:text published:bool due:time:null
# add mountPosts(a, db) to wire in main.go
```

Or run the example from a clone of this repository:

```sh
TENON_PROFILE=dev go run ./examples/crud
# http://localhost:8080 (app)
# http://localhost:9090/readyz and /openapi.json (management)
```

## What is in the box

| Area | Packages | What it does |
| --- | --- | --- |
| Lifecycle | `tenon`, `app` | Ordered start and stop, graceful shutdown with drain delay, signals |
| Configuration | `config` | YAML, `.env`, environment, secret files, flags; profiles; typed `Bind`; `Secret[T]` never printed; unknown keys refused |
| HTTP | `web` | Typed handlers `func(ctx, In) (Out, error)`, controllers, generated JSON codecs (no reflection per request), HTML views and htmx fragments, RFC 9457 errors, embedded htmx |
| Security | `security` | CSP with nonces and the usual headers, CSRF (`http.CrossOriginProtection`), sessions, password login (PBKDF2, argon2 starter), TOTP, passkeys (WebAuthn), rate limits, access rules |
| Server | `server`, `acme` | Timeouts, trusted proxies and PROXY protocol, TLS from files, from an ACME CA (Let's Encrypt, TLS-ALPN-01 or HTTP-01, ARI renewal) or from a local CA |
| Data | `data`, `starters/pg`, `starters/mysql`, `starters/sqlite` | SQL on `database/sql` with `?` everywhere, generated repositories (queries from method names, `//tenon:query`, paging, optimistic locking), transactions in the context with retries, embedded migrations with checksums and a lock, SQL sessions, an in-memory cache (`cache`) |
| Observability | `observe` | `slog` JSON logs with request and trace ids, `/livez`, `/readyz` and `/openapi.json` on a separate management port |
| Tooling | `cmd/tenon` | `new`, `add`, `dev`, `build`, `release`, `generate`, `gen resource`, `routes`, `openapi`, `config`, `migrate`, `cert`, `audit`, `doctor`, `keys`, `verify`, `ci`, `version` |

### Compression

Pages, htmx fragments, JSON and other text responses of at least 1 KiB
are gzipped, with nothing to wire. A request with cookies (or HTTP
authentication) is compressed only when the browser says, in `Sec-Fetch-Site`, that the site itself or
the user sent it: a page of another site can then never measure the
compressed size of a response holding the user's secrets (the BREACH
attack). Streams, `Range` requests and responses already encoded are
left alone. `web.NoCompression()` opts a route or a group out, for a
page that shows a secret next to text an attacker could choose;
`server.compression.enabled` and `server.compression.min-size` are the
keys (ADR 0024).

### HTTP cache

`web.ETag()` on a route or a group tags each 200 response with a hash of
its body; when the browser asks again with that tag and nothing changed,
it gets an empty 304. An htmx fragment polled every few seconds then
costs almost nothing to send. `web.CacheControl("max-age=60")` sets a
route's caching policy. A response that sets a cookie is never tagged.

To save the work behind a response, package `cache` keeps values in
memory, with expiry and a bound on their number; concurrent misses on a
key share one load:

```go
products := cache.New[int, Product](cache.Options{TTL: time.Minute, MaxEntries: 10000})
p, err := products.Get(ctx, id, func(ctx context.Context) (Product, error) {
	return repo.Find(ctx, id)
})
```

Each instance of the application has its own cache: keep the TTL as
short as the data may be stale (ADR 0025).

### Uploads

A file field is declared like any other input field:

```go
type AvatarInput struct {
	Avatar  web.Upload   `file:"avatar" validate:"required,maxsize=5MB,types=image/png image/jpeg image/webp"`
	Caption string       `form:"caption" validate:"max=200"`
	Scans   []web.Upload `file:"scans" validate:"max=5,maxsize=20MB,types=application/pdf"`
}
```

`maxsize` and `types` are required on every file field, and `max` on a
list: `tenon generate` refuses a field without them. The type is detected
from the content, never trusted from the name. The client's
`Content-Type` and extension only tell a CSV from other text, or a .docx
from other zip files. HTML, XML and SVG are always refused. The route's
body limit becomes the size of its files plus `server.max-body-bytes`,
the other routes keep 1 MiB, and `web.MaxBody(n)` sets it by hand. Upload
routes get `server.upload-timeout` (5 minutes) to read the request. A
`web.Upload` gives `Name` (cleaned, for display only), `Size`, `Type` and
`Open()`.

### Files

`tenon add files` installs the `files` module. It keeps files in two
zones under `files.dir` (`data/files`): `files.Public`, served under
`files.public-path` (`/files`), and `files.Private`, which has no URL.

```go
store := a.Need[*files.Store]()

f, err := store.Save(ctx, in.Avatar, files.Public) // files.ErrType for HTML, SVG…
url := store.URL(f.Key)                            // keep f.Key in your table

// A private file, after the handler has checked who asks:
return store.Download(ctx, files.Private, inv.Key, files.As(inv.Name))
```

The server chooses the keys and detects the type again from the content.
`Write` stores a file the application made, `Open` reads one, `Delete`
removes one. Public files are cached for a year; private ones are never
cached. Both are sent with headers that keep the browser from running
them. When saving the row that holds a key fails, delete the file; delete
a replaced file after the commit (`db.AfterCommit`). `files.public-url`
points `URL` at a CDN. `tenon add` adds `/data/files/` to `.gitignore`,
and `tenon dev` does not restart when the application writes there. A
boosted htmx link to a file is redirected so that the browser loads it
itself, and `files.download-timeout` (30 minutes) replaces
`server.write-timeout` while a file is sent. In a
container, mount a volume on `files.dir`. `files.WithBackend` stores files
elsewhere, such as S3.

### Realtime

`tenon add sse` installs the `sse` module: Server-Sent Events, with htmx's
`hx-sse` extension embedded and linked by `web.Head()`. A stream is a page
route with its own access rule; its handler chooses the topics, never the
browser:

```go
hub := a.Need[*sse.Hub]()
a.GET("/events", func(ctx context.Context, _ web.NoInput) (web.View, error) {
	u, _ := security.CurrentUser(ctx)
	return hub.Subscribe(ctx, "orders", sse.Topic("user", u.ID))
}, security.LoggedIn())

hub.Publish(ctx, "orders", sse.Signal("orders-changed"))            // the page reloads a part
hub.Publish(ctx, sse.Topic("user", id), sse.HTML(views.Notice(n))) // htmx swaps the fragment
```

```html
<div hx-sse:connect="/events" hx-target="#notices" hx-swap="afterbegin"></div>
<section hx-get="/orders/list" hx-trigger="orders-changed from:body">…</section>
```

A signal is the safest default: each page reloads with its own user's
rights. A fragment is rendered once and sent to every subscriber of its
topic, so per-user content goes to a per-user topic (`sse.Topic` turns
any id, an e-mail included, into a valid topic). A stream closes after `sse.max-age` (5 minutes) and the browser
reconnects through the access rule, so a logout stops the events. A
signal already waiting for a client is not queued twice, and a client
too slow to read is dropped and reconnects: a page that must not miss a
change reloads on reconnection too
(`hx-trigger="orders-changed from:body, htmx:sse:after:connection from:body"`); `sse.max-streams`
(10 000) bounds the streams of an instance; shutdown closes them at once.

On its own, the hub reaches the browsers connected to the instance that
published, and inside a transaction you publish after the commit
(`db.AfterCommit(ctx, func() { hub.Publish(…) })`). With several
instances, `tenon add sse-relay` adds `a.Install(sse.Relay(db))` and its
migration: each event becomes a row of `tenon_events`, written in the
transaction of the context (a rollback sends nothing, a commit sends it),
and every instance reads the rows of the others every
`sse.poll-interval` (1s). Rows are deleted after `sse.retention` (1
minute); an instance that starts does not replay older events. A
transaction that commits up to 30 seconds after a later one (and before
10 000 later events) still has its events delivered.

### Dev UI

While `tenon dev` runs, `http://localhost:8080/_tenon/` shows the running
application: its routes, its configuration with where each value comes
from (secrets masked), its migrations with a button that applies the
pending ones, its tests, its modules and their keys, and the audit.

After each change that goes live, `tenon dev` runs the tests of the
packages it can affect (every package at start and with Run all), and
shows the result in the console, the top bar and the Tests page: each
package with its coverage, down to the lines no test runs, and each
failure with its output and a link that opens the file at the line.
`TENON_EDITOR` sets that link, as a URL with `{file}` and `{line}` (such
as `idea://open?file={file}&line={line}`; VS Code by default).
`--test-race` adds the race detector, `--no-tests` turns tests off. The top bar
shows whether the last build passed. When the application does not
compile, the pages keep the last data they had.

The Dev UI answers only this machine, and only requests for `localhost`
(or `127.0.0.1`, `[::1]`) with the proxy's port; its buttons need the
page's token. It lives in code built with the `tenondev` build tag, which
only `tenon dev` uses: `tenon build` and `tenon release` refuse a binary
that holds it.

### Modules

Every feature is switched on with one explicit line in the wiring
function, and `tenon add` writes it: `tenon add --list` shows the
catalog (databases, security, web, operations), `tenon add --info sqlite`
what a module does, its configuration keys with their defaults and an
example, and `tenon add sqlite` shows the diff (wiring line, imports,
embedded files, keys commented in `config/application.yaml`), asks, runs
`go get` for a starter and writes the files. To remove a module, delete
its line: the application then refuses its leftover keys, and
`tenon doctor` names the module they belong to. A module of your own
implements `tenon.Module` and is installed with `a.Install(m)`.

### Mail

`tenon add mail` installs the `mail` module with an example template.
The application then sends with one call:

```go
mailer := a.Need[*mail.Mailer]() // in the wiring function
err := mailer.Send(ctx, mail.Message{
	To:       []string{user.Email},
	Template: "welcome", // mail/welcome.html
	Data:     map[string]any{"Name": user.Name, "ConfirmURL": url},
})
```

A template is `mail/<name>.html`. It defines `subject` and `content`,
laid out with blocks that mail clients render, such as
`{{template "button" args "Label" "Confirm" "URL" .URL}}`. The blocks are
header, paragraph, button, image, divider, columns and footer, coloured
by `mail.theme.*`. `mail/<name>.txt` gives the text part, which is
otherwise derived from the HTML. A message can also carry `Subject`,
`HTML` or `Text` directly, and attachments.

The mailer sends with SMTP, configured under `mail.smtp`: STARTTLS by
default, never falling back to clear text, implicit TLS, or `none`, which
only the `dev` profile accepts. The sender is `mail.from`. Under
`tenon dev` with the `dev` profile, nothing leaves: each message appears live in the Mail page
of the Dev UI, with its HTML at desktop and phone widths, its text part,
its headers and attachments. The inbox outlives restarts of the
application. The same page previews each template with
`mail/<name>.sample.json`. To check real delivery in preproduction, point
`mail.smtp` at a Mailpit or any SMTP server.

### Jobs

`tenon add jobs` installs the `jobs` module after the database and
creates its migration for the three dialects. A job is a typed function,
defined while wiring and enqueued from anywhere:

```go
q := a.Need[*jobs.Queue]()
welcome := jobs.Define(q, "welcome", func(ctx context.Context, in WelcomeArgs) error {
	return mailer.Send(ctx, mail.Message{To: []string{in.Email}, Template: "welcome"})
}, jobs.OnQueue("mail"))
jobs.Schedule(q, "purge-sessions", "0 3 * * *", purgeSessions)

// In a handler, inside db.Tx: the job is committed or rolled back with the rest.
err := welcome.Enqueue(ctx, WelcomeArgs{Email: user.Email}, jobs.Unique(user.ID))
```

Jobs live in the `tenon_jobs` table of the application's database:
nothing else to deploy. Several instances share the queue, each job is
claimed by one of them. `jobs.In`, `jobs.At` and `jobs.Unique` delay or
deduplicate a job; `tenon generate` encodes the arguments without
reflection. A failed job is retried with a growing delay (15s, doubling,
up to 6h, `jobs.backoff.*`), up to `jobs.max-attempts`; it returns
`jobs.Cancel(err)` to stop now, or `jobs.RetryIn(d, err)` to choose the
delay. Delivery is at least once: an instance that dies mid-job leaves it
to another after its timeout, so a job must be safe to run twice.

A schedule takes a 5-field cron spec, `@daily` and the like, or
`@every 10m`, in `jobs.timezone`. Each slot runs once across all
instances; after a time with no instance up, only the latest missed slot
runs. `jobs.queues` sets the workers per queue. `jobs.enabled: false`
keeps an instance from running jobs: it still enqueues them, for a web
tier apart from the workers. Tests run the queued jobs with `q.Drain(ctx)`
and a schedule's slot with `q.Tick(ctx, now)`.

Under `tenon dev`, the Jobs page of the Dev UI shows the counts per queue
and state, the newest jobs with their last error, each job's arguments,
and the schedules with their next and last slot. It updates as jobs run,
and offers Retry on a failed job, Cancel on a queued one, Run now on a
schedule and Delete finished jobs.

Claiming uses `FOR UPDATE SKIP LOCKED`: PostgreSQL, MySQL 8.0+ or
MariaDB 10.6+. SQLite needs 3.35+, which the `sqlite` starter has.

## Commands

The CLI is declared in each project with the `tool` directive of
`go.mod`: run it as `go tool tenon <command>`, and
`go tool tenon <command> -h` for its options.

| Command | What it does |
| --- | --- |
| `new app <dir> [--db sqlite\|pg\|mysql]` | Create an application: pages, JSON API, tests, configuration per profile |
| `add [--yes] <module>...`, `add --list`, `add --info <module>` | Add a module (database, security, …) to the application after showing the diff; list the catalog; describe a module, its keys and an example |
| `dev` | Run the application with rebuild, restart and browser reload; the Dev UI at `/_tenon/` |
| `generate [--check] [dir ...]` | Write `Bind`, `Validate`, JSON codecs and schemas from the types; `--check` fails if they are out of date |
| `gen resource <Name> <field:type>...` | Add a table: migrations for each database, entity and repository, JSON API, pages, tests |
| `routes` | List the routes: method, pattern, access rule, input and output |
| `openapi` | Print the OpenAPI document of the JSON routes |
| `config [--profile p]` | Print the resolved configuration and where each value comes from, secrets masked |
| `migrate up\|down\|status` | Apply, revert or list the database migrations |
| `cert install\|uninstall\|path` | Manage the local development CA (`server.tls.mode: local`) |
| `audit [--offline] [--format text\|sarif] [--binary f]` | Check the application before it ships: `go.mod`, Tenon's security rules, govulncheck, front-end assets against OSV, committed secrets, licences, `doctor`; `--binary` re-audits a shipped binary or its `.vulns` summary |
| `doctor [--profile prod]` | Check the configuration a deployment uses: Go version, TLS, trusted proxies, CSRF, log level; required values left unset are listed as provided at deploy time; unknown keys name the module they belong to |
| `build [--target os/arch] [--size-report]` | Write a static, stripped, reproducible binary to `dist/` and check the size budget |
| `release [--push] [--release-url u] [--key f]` | Build every target of `tenon.yaml`: archives, `SHA256SUMS`, SBOMs, provenance and govulncheck summaries, OCI image, packages, installer and deployment manifests; signed when `release.signing` is set |
| `keys generate\|rotate` | Write the release signing key (`tenon.key`) and the public keyring (`tenon.pub`), or rotate it |
| `verify [--key tenon.pub] [--image ref] [dir]` | Check a downloaded release or an image: signature, sums, SBOMs against the binaries, provenance |
| `ci` | Run the pipeline: generation check, vet, tests with reports, audit, build; on a CI tag, release and publish |
| `ci init --platform <name>` | Write the CI file of a platform (github, gitlab, forgejo, bitbucket, azure, jenkins, circleci, woodpecker, shell) |
| `version` | Print the version |

## Deployment

`tenon build` writes a static, stripped, reproducible binary to
`dist/<os>_<arch>/`, for this machine or another target, and checks the
size budget of `tenon.yaml`:

```sh
go tool tenon build --target linux/arm64 --size-report
```

`tenon release` builds every target of `tenon.yaml` from a clean checkout
and writes, byte for byte the same from the same commit: archives and
`SHA256SUMS`, a multi-architecture `scratch` OCI image (no Docker needed;
`docker load` archives included, `--push` sends it to a registry), a
Dockerfile for teams that keep their own Docker chain, deb, rpm and apk
packages with a system user and a hardened systemd unit, Homebrew, Scoop
and winget manifests, and deployment manifests (Kustomize, Helm, Compose,
systemd, launchd). Every release also describes what it is made of: a
CycloneDX and an SPDX SBOM per target (modules with their `go.sum` hash,
the Go version, embedded front-end assets, licences) and an in-toto SLSA
provenance naming the tag, the commit, the CI run and the SHA-256 of
every shipped file; all are listed in `SHA256SUMS`, and `--push` attaches
each platform's SBOM to its image as an OCI referrer.

A release can be signed with a project key. `tenon keys generate` writes
`tenon.key`, the private key, and `tenon.pub`, the public keyring to
commit. The key is a hybrid of Ed25519 and ML-DSA-65 (post-quantum), and
both signatures must verify (ADR 0018). With `release.signing` set,
`tenon release` refuses to run without the key (`--key`, or the
`RELEASE_SIGNING_KEY` secret, which tests never see). It signs
`SHA256SUMS` and the image index, and pushes the image signature beside
the image. Anyone can then check a download from the project's
keyring, never from the copy shipped with the release:

```sh
tenon verify --key tenon.pub ./shop-v1.2.0/
tenon verify --key tenon.pub --image ghcr.io/acme/shop:v1.2.0
```

`tenon keys rotate` retires the current key and adds a new one; older
releases still verify. `release.signing.sigstore: true` also signs with
`cosign`, whose signatures `tenon verify` reports but does not trust.

```yaml
release:
  url: "https://github.com/acme/shop/releases/download/{{version}}"
  signing: { public-key: tenon.pub }
build:
  targets: [linux/amd64, linux/arm64, darwin/arm64, windows/amd64]
  outputs:
    archives:
    image: { repository: ghcr.io/acme/shop }
    dockerfile: true
    packages: { maintainer: "Acme <ops@acme.example>", license: Apache-2.0 }
    installers: [homebrew, scoop, winget]
    deploy: [kustomize, helm, compose, systemd, launchd]
```

`tenon ci` is the pipeline, the same on a laptop and in CI: generation
check, `go vet`, tests with JUnit and Cobertura reports, `tenon audit`
with a SARIF report, build with the size budget. On a tag in GitHub Actions, GitLab CI or Forgejo/Gitea
Actions, it releases, pushes the image to the forge's registry and
publishes the release with its assets; `release.url` then defaults to
the forge. `tenon ci init --platform github` (or `gitlab`, `forgejo`,
`bitbucket`, `azure`, `jenkins`, `circleci`, `woodpecker`, `shell`)
writes a CI file that only runs `go tool tenon ci`.

A release goes on running after it ships, and new vulnerabilities keep
being published. Each release therefore ships a govulncheck summary per
target (`<name>_<ver>_<os>_<arch>.vulns`) that `tenon audit --binary`
checks again at any time. On a scheduled pipeline, `tenon ci` only
audits the latest `v*` tag; the GitHub and Forgejo files run it daily,
and on GitLab a pipeline schedule does. The signing key reaches tag jobs
only: the GitHub and Forgejo files map `RELEASE_SIGNING_KEY` on tags,
and on GitLab it is a protected variable scoped to the `release`
environment, which only the tag job uses.

`tenon audit` blocks the pipeline and `tenon release` on a finding:

- a query built at run time;
- TLS verification switched off;
- `math/rand` for a token;
- unescaped HTML;
- a server without timeouts;
- a method called by its name;
- a vulnerability the code reaches;
- a vulnerable front-end asset;
- a committed secret;
- a denied licence;
- a production configuration that would not start.

A finding is accepted in the code with `//tenon:allow <rule> <reason>`,
and the report lists every such exception. `tenon.yaml` tunes the audit:

```yaml
audit:
  vulns:    { fail-on: reachable, db: https://vuln.go.dev }  # reachable, any or never
  licenses: { deny: [AGPL-3.0] }
  secrets:  { ignore: ["testdata/**"] }
```

The configuration picks the TLS mode in `server.tls.mode`:

- `acme`: certificates from Let's Encrypt (the default outside dev when
  `server.domains` is set).
- `files`: a certificate and key on disk, reloaded when they change.
- `local`: a name-constrained development CA; trust it once with
  `tenon cert install`.
- `off`: behind a TLS-terminating proxy, which must be listed in
  `server.trusted-proxies`.

Without a mode, the server refuses to start, except under the `dev`
profile, where it serves plain HTTP on localhost.

The database comes from `datasource.url` (`postgres://`, `mysql://` or
`sqlite:`). Migrations run as a deployment step with `TENON_MIGRATE=up`
(an initContainer, a one-off Compose service, `ExecStartPre`), or at start
with `data.migrate-on-start: true`.

`examples/crud` has a `Dockerfile` (static binary on `scratch`, non-root)
and a Kubernetes manifest in `deploy/` with a migration initContainer.

## Repository layout

```
tenon.go, app/      application and lifecycle
config/             configuration
web/                routing, handlers, views, errors
security/           headers, sessions, login, TOTP, passkeys
server/, acme/      HTTP server, TLS, ACME client
observe/            logs and health
data/               SQL access, transactions, migrations
cmd/tenon/          command-line tool
internal/           parsers, generator, local CA, dev mode
starters/           optional modules with dependencies (argon2, pg, mysql, sqlite)
examples/crud/      notes app on SQL: API, pages, accounts, passkeys, ZAP plan
docs/               architecture and decision records (docs/adr)
```

## Development

```sh
go build ./... && go vet ./...
go test -race ./...
go test -run='^$' -bench=. -benchmem ./...
go list -m all        # must print only github.com/smxgit/tenon
go run ./internal/catalog/gen   # after changing a module's config struct, doc or Example

# Starters and the example are modules of their own:
for m in starters/* examples/crud; do (cd $m && go vet ./... && go test -race ./...); done

# PostgreSQL and MySQL tests run against compose.yaml (see its header):
docker compose up -d
for db in sqlite pg mysql; do (cd examples/crud && TENON_TEST_DB=$db go test ./...); done
```

Structural decisions are recorded in [`docs/adr`](docs/adr). The full
design is in [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) (in French).

## Roadmap

1. v0.1 Core — done
2. v0.2 Dev mode — done
3. v0.3 Security and HTTPS — done
4. v0.4 Generation: OpenAPI, `tenon routes` — done
5. v0.5 Data: migrations, transactions, SQL starters, `tenon gen resource` — done
6. v0.6 Build and distribution: minimal builds, OCI images, packages, `tenon ci` — in progress
7. v0.7 Audit and supply chain: `tenon audit`, SBOM, signatures
8. v0.8 Dev UI, continuous tests, cross-cutting features

## License

Apache License 2.0, see [LICENSE](LICENSE).
