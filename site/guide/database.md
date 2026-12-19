# The database

Tenon works with PostgreSQL, MySQL and SQLite through Go's
`database/sql`. You write the SQL of your tables in migrations and
describe each table with a Go struct; `tenon generate` writes the
repositories, with the queries their method names describe. There is no
ORM: what runs is SQL you can read, in the generated file.

## Connect

A driver is a module of its own, so the application downloads only the
one it uses:

```sh
tenon add sqlite   # or pg, or mysql
```

<<< @/code/examples/database/main.go#wire

<<< @/code/examples/database/config/application.yaml#datasource{yaml}

<<< @/code/examples/database/config/application-dev.yaml#dev{yaml}

| Database | `datasource.url` |
| --- | --- |
| SQLite | `sqlite:shop.db`, `sqlite:/var/lib/shop/shop.db` |
| PostgreSQL | `postgres://user@host:5432/shop` |
| MySQL | `mysql://user@host:3306/shop` |

Keep the password out of the file: `TENON_DATASOURCE_URL` or a secret
file (see [Configuration](./configuration#secrets)). The database is a
component: it is checked at start, by `/readyz`, and closed at stop.

## Migrations

A migration is a pair of SQL files in `migrations/`, numbered:

```text
migrations/
  0001_products.up.sql      applied in number order
  0001_products.down.sql    undoes it
  0002_orders.up.sql
  0002_orders.down.sql
```

::: details 0001_products.up.sql
<<< @/code/examples/database/migrations/0001_products.up.sql
:::

The table `tenon_migrations` records what was applied; each migration
runs in a transaction (on MySQL, DDL statements commit at once: a
migration that fails part way leaves its first changes), and a lock
keeps two instances from migrating at once. A file for one database only carries its name:
`0003_search.pg.up.sql`.

| To | Run |
| --- | --- |
| apply new migrations at each start | `data.migrate-on-start: true` (the `dev` profile of `tenon new`) |
| apply them by hand | `tenon migrate up` |
| undo the last one, or the last N | `tenon migrate down`, `tenon migrate down -n 3` |
| list them | `tenon migrate status` |
| migrate in production, with the binary | `TENON_MIGRATE=up ./shop` (also `down`, `down:N`, `status`) |

With `TENON_MIGRATE`, the binary migrates and exits instead of serving:
a deployment runs it once before starting the new version.

## Entities

A struct describes a row:

<<< @/code/examples/database/repo.go#entity

Each field is a column, named in snake_case (`PriceCents` is
`price_cents`; `db:"name"` names it otherwise). The options after the
comma:

| Tag | Meaning |
| --- | --- |
| `db:",pk"` | the primary key: an integer given by the database, or a `uuid.UUID` Tenon sets (version 7) |
| `db:",created"` | set by `Insert` |
| `db:",updated"` | set by `Insert` and `Update` |
| `db:",version"` | raised by `Update`, which fails if the row changed since it was read |
| `db:"-"` | not a column |

## Repositories

<<< @/code/examples/database/repo.go#repo

`data.CRUD` brings eight methods. The others say their query in their
name:

| Part | Examples |
| --- | --- |
| the action | `Find`, `Count`, `Exists`, `Delete` |
| a limit (Find) | `FindFirstBy…`, `FindTop10By…` |
| conditions, after `By` | `ByEmail`, `ByOwnerAndDone`, `ByStatusOrPriority` |
| an operator after a field | `LessThan`, `GreaterThanEqual`, `Between`, `In`, `NotIn`, `IsNull`, `IsTrue`, `Containing`, `StartingWith`, `Not`, `Before`, `After` |
| case-insensitive | `ByEmailIgnoreCase` |
| the order | `OrderByNameAsc`, `OrderByCreatedAtDescIDDesc` |

The parameters follow the conditions, in order. A `Find` returns one
entity (`ErrNotFound` when none), a slice, or, with a `data.Page` last,
a `data.Slice`. `tenon generate` refuses a name it cannot read, a field
that does not exist, or parameters of the wrong type, with the file and
line.

When a name would be too long, `//tenon:query` gives the SQL; its `?`
are the method's parameters. `data.Like` makes a `LIKE` pattern that
matches `%` and `_` literally, with `ESCAPE '!'` in the query.

Wire a repository with the `New…` function the generator writes:
`NewProductRepo(db)`.

## Reading and writing

<<< @/code/examples/database/main.go#crud

`Update` with a stale `Version` returns `data.ErrConflict`: two people
editing the same product cannot overwrite each other's change silently.
`db.Dialect().Unique(err)` recognises a unique constraint violation, to
answer "this email is already registered".

## Pages of results

<<< @/code/examples/database/main.go#page

```json
{"items":[…],"page":{"number":0,"size":2},"has_next":true}
```

`has_next` says whether another page follows, without counting the
whole table.

## SQL by hand

`db.QueryRow`, `db.Query` and `db.Exec` run any SQL. Write `?` for the
parameters: Tenon rewrites them for PostgreSQL (`$1`):

<<< @/code/examples/database/main.go#sql

`data.One` and `data.All` run a query and scan its rows with a function
you give: `data.All(ctx, db, scan, "SELECT …", args…)`.

## Transactions

<<< @/code/examples/database/main.go#tx

`db.Tx` runs the function in a transaction: every query made with the
`ctx` it receives, repositories included, belongs to it. It commits
when the function returns `nil`, and rolls back when it returns an
error or panics. A `Tx` inside a `Tx` joins the outer one.

On a conflict the database reports as retryable (a deadlock, a
serialization failure), `Tx` runs the function again from the start: it
must not have effects outside the database. `db.AfterCommit` is the
place for those, such as sending a receipt: it runs once the
transaction commits, and never if it rolls back.

## Full code

::: details main.go
<<< @/code/examples/database/main.go
:::

::: details repo.go
<<< @/code/examples/database/repo.go
:::
