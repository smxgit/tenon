# 0013 — `tenon gen resource` and `tenon new --db`

## Status

Accepted.

## Context

With migrations (ADR 0011) and generated repositories (ADR 0012), adding a
table to an application still takes six files written by hand: the
migration for each database, the entity, the repository, the inputs and
their validation, a JSON controller, HTML pages, and their tests. Rails and
Phoenix answer this with a scaffold generator. Tenon can do the same
without breaking its rules: what is written is plain Go, committed, and
belongs to the application from then on.

## Decision

- **`tenon new app --db sqlite|pg|mysql`** requires the starter, opens the
  database in `wire`, embeds `migrations/` and applies it at start in the
  dev profile (`data.migrate-on-start`). The generated test opens a
  temporary SQLite database, or the server named by `TENON_TEST_PG_URL` /
  `TENON_TEST_MYSQL_URL`, and skips without one.
- **`tenon gen resource Name field:type…`** writes, once (it refuses to
  overwrite a file):
  - `migrations/NNNN_create_<table>.{pg,mysql,sqlite}.up.sql` and a
    `.down.sql`: column types differ per database, so each has its file;
    every row has a UUID `id`, `created_at` and `updated_at`;
  - `<name>.go`: the entity, its repository interface, the inputs with
    `validate` tags, a JSON controller under `/api/<table>` (list with
    paging, get, create, update, delete) and `mount<Plural>(a, db)`;
  - `<name>_pages.go` and `templates/<table>.html` for html/template
    applications: list, create, edit and delete forms that work without
    JavaScript; a form with errors is shown again with status 422;
  - `<name>_test.go` when the application has the test helper of
    `tenon new`;
  - then runs `tenon generate`.
  It prints the line to add to `wire`: the generator does not edit `main`,
  which stays written by hand.
- **Field types** are `string`, `text`, `int`, `float`, `bool`, `time`,
  `uuid`; `name:type:null` makes a column nullable (a pointer in Go).
  The suffix is `:null` rather than `?`, which shells expand. Non-null
  strings are required.
- **`web.WithStatus(view, status)`** answers a page with a status other
  than 200, for forms with errors.
- **Times are scanned in UTC** whatever the driver returns, so that a value
  reads the same on every database.

## Consequences

- A resource is a starting point, not a framework feature: there is no
  runtime support to learn, and changing it means editing the files.
- templ applications get the API and tests, not pages: the pages would be
  a second set of templates to maintain. They can be added later.
- The generator is tested end to end: a generated application with a
  resource of every field type passes `go vet` and its own tests on SQLite,
  and on PostgreSQL and MySQL when their test servers are set.
