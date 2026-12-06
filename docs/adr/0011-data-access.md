# 0011 — Data access on database/sql

## Status

Accepted.

## Context

v0.5 promises migrations, transactions and SQL starters, with one exit
criterion: the same application passes its tests on PostgreSQL, MySQL and
SQLite. The root module has no dependency, so drivers live in starters;
no reflection may run per request, and `database/sql` converts most scan
destinations and arguments by reflection.

## Decision

- **Package `data` on `database/sql`.** `data.DB` wraps a `*sql.DB` and a
  `Dialect` (placeholder style, migration lock, retryable and
  unique-violation errors). No ORM, no query builder: SQL is written by
  hand.
- **One SQL text, `?` placeholders.** Queries are rewritten once to `$n`
  for PostgreSQL by a lexer that skips quotes, comments, dollar-quoted
  strings and MySQL backslash escapes (`??` is a literal `?`), and cached.
  What differs between databases goes in migration variants:
  `0002_notes.pg.up.sql` wins over `0002_notes.up.sql` on PostgreSQL.
- **Transactions travel in the context.** `db.Tx(ctx, func(ctx) error)`
  commits or rolls back on the returned error; `Exec`, `Query` and
  `QueryRow` given that ctx run in the transaction, so stores need no
  transaction parameter; a nested `Tx` joins the outer one. A
  serialization failure or deadlock (as the dialect says) replays the
  function, up to five times with jittered backoff. This replaces the
  `data.Tx(ctx, db, func(tx data.Tx) error)` form of the architecture
  document: the function keeps the signature of the code it calls.
- **No reflection per request.** Arguments of the common types
  (`uuid.UUID` as text, `time.Time` in UTC, small integers, pointers) are
  converted before `database/sql` sees them; scan destinations of the
  common types (integers, floats, bools, nullable pointers) are wrapped in
  scanners written by hand (`data.Rows`, `data.RowOne`). `One[T]` and
  `All[T]` take a scan function. The example's profile test checks it.
- **Migrations.** Files `NNNN_name[.dialect].(up|down).sql` from an
  `fs.FS` (usually `embed`), recorded in `tenon_migrations` with a SHA-256
  checksum. A changed, missing or out-of-order applied migration stops
  everything. The dialect's lock (PostgreSQL advisory lock, MySQL
  `GET_LOCK`; SQLite immediate transactions) serializes instances, and
  each migration re-checks inside its transaction that it is still
  pending. They run with `TENON_MIGRATE=up|down|down:N|status` (the
  wiring runs, nothing listens, like inspection; `tenon migrate` wraps
  it) or at start with `data.migrate-on-start`.
- **Wiring.** `a.Database(drivers...)` picks the driver from the scheme of
  `datasource.url` (a `Secret`), sets the pool from `datasource.*`, and
  registers a component that pings at start, migrates if asked, reports
  health and closes at stop. `a.Migrations(fsys)` names the files.
- **Starters.** `starters/pg` (pgx through its stdlib adapter),
  `starters/mysql` (go-sql-driver, `parseTime`, UTC) and
  `starters/sqlite` (modernc, pure Go: `CGO_ENABLED=0` stays possible;
  WAL, foreign keys, busy timeout and immediate transactions by default).
  Each one runs the conformance suite `data/datatest`.
- **Shared sessions.** `security.SQLStore` keeps sessions in a table and
  purges the expired ones, so several instances share them.
- **Tests against real servers** read `TENON_TEST_PG_URL` and
  `TENON_TEST_MYSQL_URL` and skip without them; SQLite always runs.
  `compose.yaml` starts both servers on loopback. Each test gets a
  database of its own, dropped at the end.

## Consequences

- Applications keep plain SQL and `database/sql` types; anything
  `database/sql` accepts still works, only slower when it reflects.
- Portable SQL is the application's job: the dialect covers placeholders,
  locks and error classes, not types or functions, which go in migration
  variants.
- The example is now a module of its own (`examples/crud/go.mod`), since
  it imports the three starters; `go test ./...` at the root no longer
  covers it.
