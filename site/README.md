# Tenon's documentation site

The source of https://smxgit.github.io/tenon/, built with
[VitePress](https://vitepress.dev).

- `guide/`, `reference/`, `index.md`: English pages, the source.
- `fr/`: the French pages. A page not translated yet is a stub that
  `gen` writes: a notice, then the English page included.
- `code/`: a Go module. `code/examples` holds every example the pages
  include (`<<< @/code/examples/...#region`), compiled and tested;
  `code/gen` writes `reference/` and the French stubs.

```sh
npm ci && npm run dev                  # http://localhost:5173/tenon/
cd code && go test ./... && go run ./gen   # after a change in Tenon or a new page
npm run build                          # what the workflow publishes
```
