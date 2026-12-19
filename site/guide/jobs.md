# Background jobs

A **job** is work done outside the request: sending an e-mail, resizing
an image, calling a slow service. The `jobs` module keeps jobs in the
application's own database, retries those that fail with growing delays,
and runs scheduled jobs once per slot, however many instances run.

## Install

```sh
tenon add jobs
```

`tenon add jobs` adds the migration of the jobs tables (a file per
database; the one of your driver runs) and the wiring line. The queue then starts after the database
and its migrations, and stops before it.

<<< @/code/examples/jobs/main.go#wire

## Define a job

A job is a typed function: its argument is a struct, stored as JSON
with the job.

<<< @/code/examples/jobs/main.go#define

`jobs.Define` gives the job a name, unique in the application, and
returns a `*jobs.Job[Confirmation]` to enqueue it. Its options:
`jobs.OnQueue("mail")` (a queue with its own workers),
`jobs.MaxAttempts(n)`, `jobs.Timeout(d)`.

What the function returns decides what follows:

| Returned | Then |
| --- | --- |
| `nil` | the job is done |
| an error | it runs again later: 15 s, 30 s, 1 min… up to 6 h between attempts, 10 attempts in all |
| `jobs.RetryIn(d, err)` | it runs again after `d`, still counted as an attempt |
| `jobs.Cancel(err)` | it fails at once, without retrying |

A job runs **at least once**: if an instance dies while it runs, it runs
again elsewhere. Write it so that running it twice does no harm, for
instance by recording what it already did.

## Enqueue

<<< @/code/examples/jobs/main.go#enqueue

Enqueued inside a `db.Tx`, the job is part of the transaction: if the
order is rolled back, the job never existed, and no e-mail leaves for
an order that is not there. Enqueued outside, it is saved at once.

`jobs.In(d)` and `jobs.At(t)` delay the job; `jobs.Unique(key)` refuses
a second job of the same name and key while the first is queued or
running:

<<< @/code/examples/jobs/main.go#unique

## Schedules

`jobs.Schedule(q, name, spec, fn)` runs `fn` at each slot of a cron
spec, in `jobs.timezone`:

| Spec | Runs |
| --- | --- |
| `0 3 * * *` | every day at 3:00 |
| `*/15 * * * 1-5` | every 15 minutes, Monday to Friday |
| `@hourly`, `@daily`, `@weekly`, `@monthly` | |
| `@every 10m` | every 10 minutes (one minute at least) |

Each slot runs once across all instances. After a time with no instance
up, only the latest missed slot runs.

## Configuration

<<< @/code/examples/jobs/config/application.yaml#config{yaml}

`jobs.enabled: false` keeps an instance from running jobs while it can
still enqueue them: instances that serve requests, and others that run
the jobs.

## Watch and test

The Jobs page of the Dev UI lists the jobs by state (queued, running,
done, failed, cancelled), with their arguments and last error, and
retries or cancels one. The queue is a component: `/readyz` reports it.

In a test, set `jobs.enabled: false` and call `q.Drain(ctx)`: it runs
every due job, and those they enqueue, in the test itself. `q.List`
returns the jobs in a given state. The test gets the queue by wrapping
the wiring function:

<<< @/code/examples/jobs/main_test.go#start

## Full code

::: details main.go
<<< @/code/examples/jobs/main.go
:::
