# Migrations

Each change of the schema is a pair of files, applied in the order of
their number and recorded in the table `tenon_migrations`:

    0001_create_articles.up.sql     applies the change
    0001_create_articles.down.sql   reverts it (optional)

A file for one database only carries its name, and replaces the common
one there: `0001_create_articles.pg.up.sql`, `.mysql.up.sql`,
`.sqlite.up.sql`. An applied migration must not change: write a new one.

`go tool tenon gen resource` writes the migration of a new table here.
`go tool tenon migrate status|up|down` runs them by hand; in production,
`TENON_MIGRATE=up ./bookshelf` applies them and exits.
