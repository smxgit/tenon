---
layout: home

hero:
  name: Tenon
  text: Go web apps, secure by default
  tagline: HTML pages with templ and htmx, JSON APIs, a database, realtime and background jobs. One binary to deploy, no magic.
  image:
    src: /favicon.svg
    alt: Tenon
  actions:
    - theme: brand
      text: Get started
      link: /guide/introduction
    - theme: alt
      text: Quick start
      link: /guide/quick-start
    - theme: alt
      text: Tutorial
      link: /tutorial/
    - theme: alt
      text: GitHub
      link: https://github.com/smxgit/tenon

features:
  - icon: 🧩
    title: Typed handlers
    details: A handler is a function that takes its input and returns its output. Tenon reads the form or the JSON and writes the page or the response.
  - icon: ⚡
    title: templ and htmx
    details: Pages checked by the compiler, and parts of a page that update without writing JavaScript.
  - icon: 🔒
    title: Secure by default
    details: CSRF protection, a strict Content-Security-Policy, safe sessions and an access rule on every page, on from the first line; logins slowed down against guessing.
  - icon: 🗄️
    title: SQL without surprises
    details: PostgreSQL, MySQL or SQLite, with migrations and repositories written for you as plain Go you can read.
  - icon: 📡
    title: Realtime and jobs
    details: Push updates to open pages, send mail, run work in the background, upload files.
  - icon: 📦
    title: One binary
    details: The application, its pages, files and configuration in one program, with health checks, TLS and signed releases.
---
