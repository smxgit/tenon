# Pages with html/template

The guides use [templ](./pages), but `tenon new app` without
`--with templ` writes its pages with Go's own `html/template`: no tool
to install, templates you can edit without generating code. Everything
else stays the same: handlers return a `web.View`, the layout wraps the
pages, htmx gets the fragment alone.

## The templates

::: v-pre
A template is HTML with actions between `{{` and `}}`. Each one is
named with `define`:
:::

<<< @/code/examples/htmltemplate/templates/products.html#products{html}

::: v-pre
`{{range .}}` repeats its content for each element of the data, and
`{{.Name}}` writes a field. `html/template` escapes what it writes for
the place it writes it: a product named `<b>Espresso</b>` shows as text.
:::

## Parse them once

<<< @/code/examples/htmltemplate/main.go#parse

`//go:embed` puts the files in the binary, and `template.Must` stops the
program at startup if a template does not parse.

## The layout

<<< @/code/examples/htmltemplate/templates/layout.html#layout{html}

`web.TemplateLayout(templates, "layout")` makes a layout from it: the
template receives `.Head`, which holds the htmx script, the stylesheets
and the favicon, as `web.Head()` does with templ, and `.Content`, the
page.

## Answer with a template

<<< @/code/examples/htmltemplate/main.go#wire

`web.Template(templates, "products", list)` is a view: it renders the
template `products` with `list` as its data (the `.` of the template).
Under htmx, the answer is the template alone, without the layout.

## templ or html/template?

| | templ | html/template |
| --- | --- | --- |
| Mistakes in a page | found when compiling, with the line | found when the page is rendered, or at startup |
| Data of a page | typed parameters | one value, `.` |
| Editor | completion and checks with templ's extension | HTML with Go actions |
| Tooling | `templ generate`, run by `tenon dev` | none |

Both escape what they write. Pick templ for an application that grows;
`html/template` suits a few pages, and stays in the standard library.

## Full code

::: details main.go
<<< @/code/examples/htmltemplate/main.go
:::

::: details templates/layout.html
<<< @/code/examples/htmltemplate/templates/layout.html
:::

::: details templates/products.html
<<< @/code/examples/htmltemplate/templates/products.html
:::
