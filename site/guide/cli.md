# The tenon command

`tenon` is the command line of the framework. A project made with
`tenon new app` records it as a Go tool at the project's own version, so
inside a project you run it with `go tool tenon`. Every command has its
help (`go tool tenon <command> -h`), copied in the
[reference](../reference/cli).

## By stage

| Stage | Command | Does |
| --- | --- | --- |
| Create | `tenon new app <dir>` | a new application (`--with templ`, `--db sqlite\|pg\|mysql`) |
| | `tenon add <module>` | a module: its wiring line and keys, see [Modules](./modules) |
| | `tenon gen resource <Name> <field:type>...` | a table with its repository, API, pages and tests |
| Develop | `tenon dev` | rebuild, reload, the Dev UI and affected tests, see [the Dev UI](./dev-ui) |
| | `tenon generate` | the `Bind`, `Validate` and JSON code of your types; `tenon dev` runs it on save |
| | `tenon migrate up\|down\|status` | the database migrations |
| Inspect | `tenon routes` | every route with its access rule, input and output |
| | `tenon config` | the resolved configuration and where each value comes from |
| | `tenon openapi` | the OpenAPI document of the JSON routes |
| Check | `tenon audit` | rules, vulnerabilities, secrets, licences, see [Audit](./audit) |
| | `tenon doctor` | the production configuration, before a deployment |
| Ship | `tenon build`, `tenon release`, `tenon ci` | binaries, images and packages |
| | `tenon keys`, `tenon verify` | signing releases and checking them |
| | `tenon cert` | the local certificate authority of `server.tls.mode: local` |

## Inspect an application

`routes`, `config` and `openapi` run your main package in **inspection
mode**: the wiring function runs, nothing starts and nothing listens. They
read the configuration as the application would, from the current
directory and the environment. Without `-profile` or `TENON_PROFILE`,
they use `dev`:

```sh
go tool tenon routes
```

```text
METHOD  PATTERN            ACCESS  INPUT           OUTPUT         NOTE
GET     /{$}               public  -               web.View       html
GET     /greet             public  main.NameInput  web.View       html
GET     /api/hello         public  main.NameInput  main.Greeting
GET     /static/{path...}  public  -               -
```

`-profile prod` looks at production instead; a fresh application made
with `--db` then stops on `datasource.url: is required`, since the
database address is only in `application-dev.yaml`: give it with
`TENON_DATASOURCE_URL`.

`tenon config` shows each key that has a value, with the file and line,
or the variable, that set it. Secrets are masked:

```sh
go tool tenon config
```

```text
KEY                    VALUE   ORIGIN
data.migrate-on-start  true    application-dev.yaml:11:21
datasource.url         ******  application-dev.yaml:9:8
log.format             text    application-dev.yaml:4:11
log.level              debug   application-dev.yaml:5:10
```

`-json` prints the same as JSON, for a script.
