# The application

A Tenon application is one Go program. Its `main` function hands Tenon a
**wiring function**, which says what the application is made of: its
routes, its components, the modules it uses. Nothing is found by
scanning folders or by naming conventions: what is not in the wiring
function is not in the application.

## Run and wire

<<< @/code/examples/app/main.go#main

`tenon.Run` reads the configuration, calls `wire`, starts the
components, then serves until the program receives `SIGINT` (Ctrl-C) or
`SIGTERM` (sent by `docker stop`, systemd or Kubernetes), and shuts down
cleanly. If anything goes wrong before serving, such as an invalid
configuration key or a database that does not answer, it prints the
error and exits with status 1: the application never runs half-wired.

`wire` returns an `error`: return one to stop the start with your own
message.

## Components: start and stop

A **component** is a value that needs work before the application
serves, or after it stops: a connection pool, a cache to fill, a
background worker. `a.Add` registers it under a name:

<<< @/code/examples/app/main.go#component

Tenon calls `Start` on each component, in the order they were added,
before the first request is served, and `Stop` in the reverse order at
shutdown, after the last request: a component added after another can
use it in its own `Start` and `Stop`. A component implements only the
methods it needs; a `Start` that returns an error stops the start, and
the components already started are stopped.

## Share values: Provide and Need

`a.Provide` shares a value with the rest of the wiring, and `a.Need`
finds it by its type:

<<< @/code/examples/app/main.go#need

`a.Need[*Catalog]()` returns the value given to `a.Provide(catalog)`.
When nobody provided it, the application does not start, and the error
names the type:

```text
wiring: app: no value of type *main.Catalog was provided
```

Provide and Need work only during wiring: once the application serves,
the values are plain variables of your handlers. There is no container
looked up at each request.

## Modules

A **module** is a feature switched on with one line: realtime events,
mail, background jobs, uploads… `a.Install(sse.Module())` binds the
module's configuration and registers its routes and components; the
module then provides its values, such as `*sse.Hub` above, to `a.Need`.
`tenon add <module>` writes that line for you, with the module's
configuration keys, commented, in `config/application.yaml`. The
[module reference](../reference/modules) lists them all.

## Health

Tenon serves two addresses on a separate **management port**
(`management.addr`, `localhost:9090` by default), away from the
application's traffic:

| Address | Answers 200 when |
| --- | --- |
| `/livez` | the process runs |
| `/readyz` | every health check passes, and the application is not shutting down |

A component joins `/readyz` by implementing `CheckHealth`:

<<< @/code/examples/app/main.go#health

While a check fails, `/readyz` answers 503, so a load balancer or
Kubernetes stops sending requests to this instance:

```json
{"status":"down","checks":[{"name":"catalog","status":"down"},{"name":"tls","status":"up"}]}
```

The answer gives each check's name and state, not its error: the reason
("the catalog is empty") goes to the logs, where the people who run the
application can read it, and not to whoever calls the port.

The management port listens on `localhost:9090` by default, out of reach
from other machines. For probes that come from outside the host, such
as Kubernetes', set `management.addr: ":9090"`, and keep the port off
the public network.

## Shutdown

On `SIGTERM`, Tenon:

1. turns `/readyz` red, so no new traffic arrives;
2. waits `server.shutdown.drain-delay` (0 by default; a few seconds
   behind a load balancer, so it notices);
3. runs the functions given to `a.OnShutdown`, which end long-lived
   responses such as event streams;
4. waits for the requests in progress, up to
   `server.shutdown.timeout` (30 s);
5. calls `Stop` on the components, in reverse order.

## Full code

::: details main.go
<<< @/code/examples/app/main.go
:::
