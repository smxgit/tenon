# 0006 — An application API centred on business code

## Status

Accepted.

## Context

The v0.1 and v0.2 API worked but asked too much of applications:

- every input type needed a hand-written `Bind` method;
- routes were declared on `API(prefix)` and `Pages(prefix)` groups, and
  it was unclear when to make a new group;
- every group repeated its access rule;
- `main` called `fs.Sub` to reach the embedded `config/` and `static/`;
- a layout needed a closure over the asset set to know the stylesheet URL.

The rule we keep: complexity belongs in the framework, applications hold
business code. This work comes before v0.3 so that security is built on
the final API.

## Decision

- **Inputs are declared with struct tags**: `path`, `query`, `form`,
  `header`, `cookie`, `json`, plus `default` and `validate` (`required`,
  `min`, `max`, `len`, `email`, `oneof`, `trim`). `tenon generate` writes
  `Bind` and `Validate` in `zz_tenon_gen.go`, readable code that calls
  `web/bind` and is committed. No reflection runs per request. `tenon dev`
  regenerates before each build; `tenon new` writes the file.
- Inputs are found from their tags and from handler signatures
  `func(context.Context, In) (Out, error)`. A hand-written `Bind` is kept;
  a hand-written `Validate` is called by the generated `Bind`.
- JSON fields are decoded through a private struct holding only the
  `json`-tagged fields, so a body cannot set a path or header field.
- Conversion problems answer 422 with every field at once; a malformed
  path parameter answers 404, since no resource has that path.
- **Routes use their full path on the app**: `a.GET("/api/notes/{id}", h)`.
  The response kind is deduced at registration from the output type: a
  `web.View` answers HTML with the layout (the fragment alone for htmx),
  anything else answers JSON. This check uses reflection at startup only.
  `a.Group(prefix, opts...)` stays for a shared prefix, rule or
  middleware. `APIGroup` and `PageGroup` are removed.
- **Controllers** declare routes next to their methods:
  `//tenon:controller /api/notes` on the type (optional),
  `//tenon:get /{id}` (or post, put, patch, delete, with an optional
  `public`) on exported handler methods. `tenon generate` writes a
  `Routes(*web.Group)` method; `main` calls `a.Mount(&NoteAPI{...}, opts...)`.
  Plain `a.GET` stays the way for small applications.
- **Access**: `a.Access(web.Public())` or `a.Access(web.Require(rule))`
  sets the rule of every route that declares none. It must come before the
  routes. Without it, default deny still applies: a route without a rule
  is a startup error.
- **Views**: `a.Layout(layout)` takes a templ layout
  `func(templ.Component) templ.Component` as it is (generic parameter, no
  templ import) or `web.TemplateLayout(t, "layout")` for html/template.
  `a.Page("/", Home())` serves a fixed view. `web.Head()` renders the htmx
  script, the stylesheets at the root of the static files and the favicon;
  `web.Asset(ctx, "logo.png")` gives a fingerprinted URL.
- **Files**: `tenon.Embed(files)` takes the application's `embed.FS` and
  uses `config/` for configuration and `static/` for public files served
  under `/static`.
- **Favicon**: `web.favicon` in `application*.yaml` names a static file;
  otherwise `favicon.svg`, `.ico` or `.png` in `static/`; otherwise Tenon's
  own icon. `/favicon.ico` answers 204 when the application has no `.ico`,
  so browsers log no 404.
- Unmatched requests get the error format of the closest route (by
  shared leading path segments): problem+json near JSON routes, the error
  page in the layout near HTML routes.

## Consequences

- The roadmap's directive and binder generation (planned for v0.4) moves
  into this refactor; v0.4 keeps OpenAPI and the other generators.
- Existing applications change `a.API`/`a.Pages` to `a.GET` or
  `a.Group`, replace hand-written `Bind` with tags when they wish, and
  replace `WithConfig(config.Options{FS: ...})` with `tenon.Embed(files)`.
- `web.Register` is exported so that wrappers can add typed routes; Go
  does not allow explicit type arguments on generic methods.
- A route table command (`tenon routes`) is left for later: it needs the
  application's wiring.
