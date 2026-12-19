# Introduction

Tenon is a framework for building web applications in [Go](https://go.dev).
It covers what most applications need: HTML pages, forms, a JSON API, a
database, accounts and logins, file uploads, e-mail, background work and
pages that update live. The result is **one program** you copy to a
server and run.

This guide assumes you know how the web works (HTML, forms, HTTP) but
**not Go**. Where a page uses something particular to Go, a box like the
one below explains it.

::: tip Go corner
Go is a compiled language: `go build` turns your code into a single
executable file, with everything it needs inside. There is no runtime to
install on the server, and many mistakes (a misspelled name, a wrong type)
are caught before the program ever runs.
:::

## A taste

A Tenon application is a Go program with a function, by convention called
`Wire`, that says what the application is made of. Here is a whole
application with one page:

<<< @/code/examples/taste/app.go#wire

And the page itself, written with [templ](https://templ.guide), a language
for HTML that becomes Go code:

<<< @/code/examples/taste/hello.templ#view

When someone opens `/`, Tenon renders `Hello("Ada")` and sends the HTML.
`web.Public()` says that anyone may see the page. Every page must say
who may see it: Tenon refuses to start if one does not, so a page is
never left open by mistake.

::: tip Go corner
`func Wire(a *tenon.App) error` declares a function named `Wire`. It takes
one parameter, `a`, whose type is `*tenon.App` (a pointer to Tenon's
application, which the function can change), and it returns an `error`.
Returning `nil` means "no error". Go has no exceptions: a function that
can fail returns an error, and the caller checks it.
:::

## What makes Tenon different

- **Secure by default.** Protection against forged requests (CSRF), a
  strict Content-Security-Policy, safe cookies and timeouts are on from
  the start. Turning one off is a visible line of configuration.
- **No magic.** Everything the application uses is created in `Wire`,
  in plain sight. The code Tenon generates for you is ordinary Go, saved
  in your project, that you can read.
- **Standard Go.** Every page and every API is a plain `http.Handler`, the
  interface of Go's standard library: any tool written for it works with
  Tenon.
- **One binary.** Pages, static files and configuration are compiled into
  the program. Health checks, TLS certificates and signed releases come
  with it.

## Where to go next

1. [Install Go and Tenon](./installation).
2. [Create your first application](./quick-start).
