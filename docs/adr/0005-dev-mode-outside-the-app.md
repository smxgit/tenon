# 0005 — Dev mode lives outside the application

## Status

Accepted.

## Context

`tenon dev` rebuilds and restarts the application on every save, hides the
restart behind a stable proxy, reloads the browser and shows build errors.
The architecture planned a `devmode/` package compiled into the application
under the `tenondev` build tag, with a CI check that no `devmode` symbol
reaches a production binary.

The reload script, the event stream and the build error page do not need
anything from inside the application: the proxy sees every response.

## Decision

- Everything dev-only runs in the `tenon` CLI process: file watching,
  builds, the proxy, the reload script (`/_tenon/reload.js`), the event
  stream (`/_tenon/events`) and the build error page. There is no
  `devmode/` package and no `tenondev` build tag in v0.2.
- The proxy inserts `<script src="/_tenon/reload.js"></script>` before
  `</body>` in uncompressed `text/html` responses only. Other responses
  pass through untouched.
- The application under development is built exactly like a production
  binary and started with `TENON_PROFILE=dev` (unless the user sets a
  profile), `TENON_SERVER_ADDR=unix:<dir>/app-N.sock` and
  `TENON_MANAGEMENT_ADDR=unix:<dir>/mgmt-N.sock`. Each instance gets its own
  sockets, so the next instance starts while the previous one still serves.
  The proxy switches once `/readyz` answers 200 on the new management
  socket, then sends SIGTERM to the previous instance.
- A failed build leaves the previous instance serving; the browser shows
  the error page and returns to the application on the next good build.
- `tenon new` generates `html/template` views by default, with no
  dependency. `--with templ` generates templ views instead and declares
  templ with the `tool` directive. No `starters/templ` module is needed:
  `templ.Component` has the same `Render(ctx, w) error` method as
  `web.View`, so components are views as they are.

## Consequences

- No dev code can leak into production binaries, so the CI symbol check is
  not needed for v0.2.
- The Dev UI (`/_tenon`, v0.8) needs data from inside the application
  (modules, resolved configuration). That will be revisited then: either a
  management endpoint the CLI reads, or the `tenondev` tag.
- Applications must accept `unix:` addresses for both servers, which
  `server` already does.
- A Content-Security-Policy (v0.3) must allow `'self'` scripts for the
  reload script to run; the proxy may relax the header in dev only.
