# bookshelf

A [Tenon](https://github.com/smxgit/tenon) application.

| Command | What it does |
| --- | --- |
| `go tool tenon dev` | Run on http://localhost:8080 with rebuild and browser reload |
| `go test ./...` | Run the tests |
| `go build` | Build the binary |
| `TENON_PROFILE=prod ./bookshelf` | Run with the production profile |

Layout:

- `main.go`: wiring, the only place where dependencies are created.
- `api.go`: the JSON API under `/api`.
- `pages.go`, `views.templ`: HTML pages, enhanced with htmx.
- `static/`: files served under `/static` with fingerprinted URLs.
- `config/`: configuration per profile, embedded in the binary.
