# 10. Tests, build, and deployment in a container

The shelf works. We test it as a visitor would, build a binary, then an
image that runs in a container, with the configuration of production.

## A test of the whole path

`main_test.go` starts the application, as `go test` does for each test.
Add, at the end, a test that signs up, adds a book, and finds it on the
shelf and in the API:

<<< @/code/tutorial/step10/main_test.go#addbook

The `http.Client` keeps the session cookie in its **cookie jar**, and
follows redirects as a browser does: after the sign-up, it is on `/`.
The book form holds a file field, so it is sent as
`multipart/form-data`, like the browser does.

```sh
go test ./...
```

`tenon dev` also runs the tests that a change concerns, after each save,
and the Dev UI shows their result at
[http://localhost:8080/_tenon/](http://localhost:8080/_tenon/).

::: tip Go corner
A test is a function `TestXxx(t *testing.T)` in a file that ends with
`_test.go`. `t.Fatalf` stops it with a message, `t.Errorf` notes a
failure and goes on. `go test ./...` runs the tests of every package of
the module.

More in [Tests](../go/tests).
:::

## A binary

```sh
go tool tenon build
```

writes a binary in `dist/<os>_<arch>/bookshelf`: one file that holds the
whole application, its pages, its configuration, its migrations, its
CSS and htmx. It runs without Go and without the project's folder.

Create `tenon.yaml` at the root of the project, to say what to make for
production:

<<< @/code/tutorial/step10/tenon.yaml

`tenon build` now checks the size of the binary against `max-size`.

## An image

Put the project in a Git repository, commit it, and tag the version:

```sh
git init
git add -A
git commit -m "Bookshelf"
git tag v0.1.0
go tool tenon release
```

The version comes from the tag, so `tenon release` needs a commit with
every file in it: with a file changed or not yet added, it refuses to
build. `.gitignore` already keeps the database and the uploads out.

`tenon release` checks the project (`tenon audit`), builds the binaries
of `targets`, and writes in `dist/` an image for each platform, as an
archive that `docker` or `podman` load:

```sh
docker load -i dist/bookshelf_0.1.0_image_linux_amd64.tar
# or: podman load -i dist/bookshelf_0.1.0_image_linux_amd64.tar
```

The image is `registry.example.com/bookshelf:v0.1.0`. It holds the
binary, runs as a user that is not root, uses the `prod` profile, works
in `/data`, and listens on port 8080.

## Production

The `prod` profile (`config/application-prod.yaml`, written by `tenon
new`) expects a proxy in front that handles HTTPS: `server.tls.mode:
"off"`, and the addresses of that proxy in `server.trusted-proxies`. For
TLS handled by the application itself, see the reference of
[configuration](../reference/configuration).

The database's address comes from the environment, not from a file of
the project: `TENON_DATASOURCE_URL`. Migrations are a step of their own,
before the application starts: `TENON_MIGRATE=up` applies them and
exits. With a volume for `/data`:

```sh
docker volume create bookshelf
docker run --rm -v bookshelf:/data \
  -e TENON_DATASOURCE_URL=sqlite:bookshelf.db -e TENON_MIGRATE=up \
  registry.example.com/bookshelf:v0.1.0
docker run -d -p 8080:8080 -v bookshelf:/data \
  -e TENON_DATASOURCE_URL=sqlite:bookshelf.db \
  registry.example.com/bookshelf:v0.1.0
```

`podman` takes the same commands. The database file and the covers
(`data/files`) live in the volume, so they outlive the container. Your
HTTPS proxy then sends its requests to port 8080.

::: tip What next
You have used most of what Tenon offers. The reference lists every key
of the [configuration](../reference/configuration), every
[module](../reference/modules), and every
[command](../reference/cli).
:::

## Full code of this step

::: details main_test.go
<<< @/code/tutorial/step10/main_test.go
:::

::: details tenon.yaml
<<< @/code/tutorial/step10/tenon.yaml
:::
