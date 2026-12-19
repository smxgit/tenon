# The Dev UI

`go tool tenon dev` is how you work on an application:

```sh
go tool tenon dev
```

- It builds and starts the application behind a stable address,
  `http://localhost:8080`, with the `dev` profile (unless
  `TENON_PROFILE` says otherwise).
- On each saved change it runs `tenon generate` (and `templ generate`
  for a templ project), rebuilds, restarts, and reloads the browser.
- A build error shows in the page, with links to the lines.
- After each change that goes live, the tests the change can affect
  run.

| Option | |
| --- | --- |
| `-addr localhost:3000` | another address for the proxy |
| `-tailwind "tailwindcss -i in.css -o static/app.css"` | rebuild the stylesheet on each change |
| `-no-tests`, `-test-race` | no tests after a change; tests with the race detector |
| `-- KEY=value …` | variables added to the application's environment |

`TENON_EDITOR` sets the link that opens a file at a line, such as
`idea://open?file={file}&line={line}`; VS Code by default.

## The pages

The Dev UI is at `/_tenon/` on the same address. It answers only this
machine: requests from another address, or with a `Host` that is not a
loopback name, are refused.

| Page | Shows |
| --- | --- |
| Overview | the application, its profile, the build state |
| Routes | each route with its access rule, input and output, as `tenon routes` |
| Configuration | each key, its value (secrets masked) and where it comes from, as `tenon config` |
| Database | the migrations, applied or not, and a button that applies them |
| Modules | the modules installed and those that can be added |
| Tests | the last run, failures with their output, and coverage line by line |
| Audit | the findings of `tenon audit`, run on demand |
| Mail | with the `mail` module, each message sent, as it would be sent, and a preview of each template |
| Jobs | with the `jobs` module, the jobs by state, to retry or cancel, and the schedules, to run now |

## Continuous tests

After each change, `tenon dev` runs the tests of the packages the
changed files belong to and of every package that imports them,
directly or not. A change to a test file runs its package only; a
change to `go.mod` runs everything. The Tests page shows the result,
and its badge stays in the navigation of every page.

The tests run without the variables `tenon dev` gives the application
only: they start the application themselves, see [Tests](./testing).
