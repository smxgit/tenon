# Quick start

In five minutes you will create an application, run it, and change a
page while it runs.

## Create the application

```sh
tenon new app hello --with templ
```

This creates a folder `hello` with a complete application: a home page, a
small form, a JSON API, tests and configuration. `--with templ` writes
the pages with [templ](https://templ.guide). The command then downloads
what the project needs, which takes a moment the first time.

The folder holds:

| File | What it is |
| --- | --- |
| `main.go` | The program: it starts Tenon and says what the application is made of |
| `views.templ` | The HTML of the pages |
| `pages.go` | The functions that answer the pages' requests |
| `api.go` | The JSON API under `/api` |
| `config/` | The configuration, one file per profile (`dev`, `prod`) |
| `static/` | CSS and other files served as they are |
| `main_test.go` | Tests |
| `go.mod` | The module: the project's name and what it depends on |

::: tip Go corner
A **module** is a Go project: a folder with a `go.mod` file that gives it
a name (here `hello`) and lists the modules it uses, with their versions.
A **package** is a folder of `.go` files that start with the same
`package` line; `package main` is the one that becomes a program.
:::

## Run it

```sh
cd hello
go tool tenon dev
```

Open [http://localhost:8080](http://localhost:8080): the home page shows a
form. Type a name and press **Greet**; the greeting appears below without
reloading the page. That is htmx at work.

`tenon dev` watches your files. When you save one, it rebuilds the
program, restarts it and reloads the browser.

::: tip Go corner
`go tool tenon` runs the `tenon` command at the exact version the project
lists in `go.mod`, so everyone working on the project uses the same one.
:::

## Look at the code

`main.go` starts Tenon and wires the application:

<<< @/code/examples/hello/testdata/hello/main.go

`a.Page("/", home())` shows the page `home` at `/`, and
`a.GET("/greet", greet)` answers the form. The pages themselves live in
`views.templ`:

<<< @/code/examples/hello/testdata/hello/views.templ

The form sends `name` to `/greet`; `hx-get` and `hx-target` tell htmx to
fetch the answer and put it in `#greeting`.

::: tip Go corner
`views.templ` is not Go: `templ generate` turns it into
`views_templ.go`, which is. `tenon dev` does it for you on each save;
never edit the generated file.
:::

## Change a page

Open `views.templ`, change the text of the `<h1>` in `home`, and save.
The browser reloads with your change.

While `tenon dev` runs, [http://localhost:8080/_tenon/](http://localhost:8080/_tenon/)
opens the **Dev UI**: the application's routes, its configuration with
where each value comes from, and the result of its tests, run again after
each change.

## Next

The tutorial builds a complete application step by step, and the guides
cover each part of Tenon. Until they are written, the
[reference](../reference/configuration) lists every configuration key,
module and command.
