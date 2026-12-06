# 0012 — Generated repositories

## Status

Accepted.

## Context

With package `data` (ADR 0011) every query is written by hand, scan
function included. Most of an application's queries are the same few
shapes: find by key, list, insert, update, delete, find by one or two
columns, count, page. Spring Data answers this with repository interfaces
whose method names are queries, implemented at run time by proxies and
reflection. Tenon cannot do it that way (no reflection per request, no
magic), but the generator that already writes Bind methods and JSON codecs
can write the implementation as plain Go.

The architecture document says "no ORM". Repositories stay short of one:
they map one table to one struct and write SQL that can be read in the
generated file, without relations, lazy loading, change tracking or a
query language.

## Decision

- **An interface marked `//tenon:repository table [Entity]`** gets an
  implementation from `tenon generate`, in `zz_tenon_gen.go`, with a
  constructor `New<Interface>(db *data.DB)`. Embedding
  `data.CRUD[T, ID]` brings `FindByID`, `FindAll`, `Insert`, `Update`,
  `Save`, `DeleteByID`, `Count` and `ExistsByID`, and names the entity;
  without it, the directive names it.
- **Entities are structs.** Each exported field is a column, named by its
  `db` tag or the snake_case of its name (`db:"-"` skips it). Options:
  `pk`, `created`, `updated` (time.Time, set by Insert and Update),
  `version` (an integer: Update writes only the row as it was read and
  returns `data.ErrConflict` otherwise). Column types: strings, booleans,
  integers up to int64, floats, `[]byte`, `time.Time`, `uuid.UUID`,
  pointers to the common ones for NULL, and named types of the basic
  kinds, converted in the generated code.
- **Keys.** A zero `uuid.UUID` key becomes a version 7 UUID at Insert; a
  zero integer key is given by the database (`RETURNING` on PostgreSQL,
  `LastInsertId` elsewhere). `Save` inserts when the key is zero and
  updates otherwise.
- **Derived queries.** `Find`, `Count`, `Exists` and `Delete` methods are
  read as Spring Data reads them: `First`/`TopN`, `By`, fields joined by
  `And`/`Or`, the operators `Not`, `LessThan(Equal)`, `GreaterThan(Equal)`,
  `Before`, `After`, `Between`, `IsNull`, `IsNotNull`, `True`, `False`,
  `Like`, `StartingWith`, `EndingWith`, `Containing`, `NotContaining`,
  `In`, `NotIn`, `IgnoreCase`, then `OrderBy` fields with `Asc`/`Desc`.
  Fields are matched by their Go names, longest first. A `data.Page` last
  parameter and a `data.Slice[T]` result give LIMIT/OFFSET pages that know
  whether more follow, without a count. Parameters are checked against
  the fields' types; every mistake stops `tenon generate` with its
  position.
- **Hand-written queries.** `//tenon:query SQL` on a method runs that SQL
  (with `?`): a SELECT returns entities, matched to fields by column name,
  or a scalar; another statement returns `error` or the rows affected.
  The number of `?` is checked against the parameters.
- **No reflection.** The generated code scans into the fields (through
  temporaries for named and small types) and passes arguments of the
  types database/sql takes as they are. `LIKE` patterns are escaped
  (`ESCAPE '!'`), `IN` lists are written at run time, an empty one being
  `1 = 0`.
- **Tested on every database.** The conformance suite (`data/datatest`)
  runs a generated repository covering each feature on PostgreSQL, MySQL
  and SQLite.

- **A missing row is a 404.** The web error handler answers 404 for an
  error that wraps `sql.ErrNoRows` (`data.ErrNotFound` is the same
  value), so a handler can return what `FindByID` returns.

## Consequences

- Common queries need no SQL and no scan function, and stay visible in
  the generated file; anything else is a `//tenon:query` or plain `data`.
- Case sensitivity of comparisons and `LIKE` is the database's (MySQL's
  and SQLite's defaults ignore case, PostgreSQL's does not) unless
  `IgnoreCase` asks for `LOWER` on both sides.
- `Update` writes every column but the key and the creation time: two
  writers without a version field overwrite each other, as with a plain
  UPDATE.
- The MySQL starter sets `clientFoundRows`, so that an update that changes
  no value still counts the row and is not taken for a missing one.
- The request-path reflection check of the example tolerates reflection
  called by a SQL driver itself (pgx looks up its scan plans by the
  destination's type): the rule covers Tenon and the code it generates.
