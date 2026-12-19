# Modules

A **module** is a feature you plug in with one line of the wiring
function: mail, background jobs, passkeys, a database driver. Some are
built in and only take keys (`server`, `log`, `security`); the others
are added with `tenon add`.

## List them

```sh
go tool tenon add --list
```

```text
messaging
  mail          Sends e-mail: one wiring line, templates with ready-made blocks, and every message captured in the Dev UI while developing.

ops
  jobs          Runs background work: jobs persisted in the application's SQL database, retried with growing delays, and cron schedules that run each slot once across instances.
  log           Sets the structured logs: minimum level and format. (built in)
…
```

`go tool tenon add --info jobs` prints everything about one: what it
does, its wiring line, each configuration key with its type and default,
and an example. The [module reference](../reference/modules) has the
same for all of them.

## Add one

```sh
go tool tenon add jobs
```

`tenon add` shows the change as a diff and asks before writing (`--yes`
applies without asking, for a script). For `jobs`, the diff has:

- the wiring line and its import:

  ```go
  db := a.Database(sqlite.Driver())
  a.Install(jobs.Module(db))
  ```

- every key of the module in `config/application.yaml`, commented out,
  with its default and description: uncomment the ones you change;
- for `jobs` and `sse-relay`, which keep their state in your database,
  the migration of their tables, one file per database.

A module that needs a database is placed after `a.Database`; one that
needs another module (`sse-relay` needs `sse`) brings it along. Several
modules can be added at once: `tenon add mail jobs`.

::: warning ErrorView
`tenon add` puts its line before an `a.Router().ErrorView(...)` line of
the wiring function. A module that declares routes then makes the
application panic at start ("call ErrorView before declaring routes"):
move the `ErrorView` line above the module's line.
:::

## Remove one

Delete its line in the wiring function, and its keys. A module never
writes anywhere else, except the migrations of `jobs` and `sse-relay`:
to drop their tables, add a migration that does.
