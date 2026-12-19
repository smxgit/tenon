# Configuration

An application's settings, such as its address, its database or a
provider's key, live outside the code, in YAML files, environment
variables and secret files. Tenon reads them all at startup, merges them,
and fills Go structs that your code reads like any other value.

## The files

`config/application.yaml` holds what every environment shares:

<<< @/code/examples/configuration/config/application.yaml#shop{yaml}

A **profile** names an environment. `TENON_PROFILE=dev` (what `tenon
dev` sets) reads `config/application-dev.yaml` on top, and
`TENON_PROFILE=prod` reads `config/application-prod.yaml`:

<<< @/code/examples/configuration/config/application-dev.yaml#dev{yaml}

Several profiles can be active, `TENON_PROFILE=prod,eu`: their files are
read in that order. The `config` folder is embedded in the binary
(`//go:embed config` in `main.go`), so a deployed application carries
its files.

## Read a section in Go

Describe the section with a struct:

<<< @/code/examples/configuration/main.go#struct

and bind it in the wiring function:

<<< @/code/examples/configuration/main.go#bind

`config.Bind[ShopConfig](a.Config(), "shop")` fills the struct from the
keys under `shop`. The struct tags say how:

| Tag | Meaning |
| --- | --- |
| `cfg:"public-url"` | the key's name, when it differs from the field's |
| `default:"20"` | the value when no source sets the key |
| `validate:"required"` | the application does not start without it |

Keys ignore case, dashes and underscores: `page-size`, `page_size` and
`pageSize` are the same key. The types are the usual ones: text,
numbers, `bool`, durations (`30s`, `5m`), lists and nested structs.

## Override for an environment

Each source overrides the ones before it:

1. the `default` tags;
2. `application.yaml`;
3. the profile files, in the order of `TENON_PROFILE`;
4. environment variables: `TENON_SHOP_GREETING` sets `shop.greeting`;
5. secret files (below);
6. the command line: `--shop.greeting=Hi`.

So the files hold the defaults, and production changes what it needs
from the environment, without a new build:

```sh
TENON_PROFILE=prod TENON_SHOP_API_KEY=… ./shop
```

Outside `dev`, Tenon also wants to know how the application is reached:
here `application-prod.yaml` says that a proxy in front of it handles
HTTPS (`server.tls.mode: "off"` and `server.trusted-proxies`); the file
is under Full code, and the choices are in [the reference](../reference/configuration).

A value can also read any environment variable, with a default:
`${PUBLIC_URL:http://localhost:8080}` in the file above. Write `$${` for
a literal `${`.

## Secrets

`config.Secret[string]` holds a value that must not leak: printed with
`fmt`, written to a log, or encoded to JSON, it shows `******`. The code
that needs the value itself asks for it:

<<< @/code/examples/configuration/main.go#value

A secret does not belong in a file of the project. In production, give
it in an environment variable, or in a **secret file**: Tenon reads the
directories `$CREDENTIALS_DIRECTORY` (systemd) and `/run/secrets`
(Docker, Kubernetes), where a file named `shop.api-key` holding the key
sets `shop.api-key`. With `validate:"required"`, a production without
the key stops at once:

```text
configuration:
config: shop.api-key: is required
```

## Mistakes stop the start

After the wiring function, Tenon checks that every key that was set was
also read. A typo does not go unnoticed:

```text
configuration:
application.yaml:7:12: unknown key shop.greting
```

The same goes for a value of the wrong type, such as `page-size: ten`:
the application does not start, and the message gives the file, the line
and the key.

## See the result

`tenon config` prints each key, its value, and where it comes from;
secrets stay hidden:

```text
$ tenon config -profile dev
KEY              VALUE                  ORIGIN
shop.api-key     ******                 application-dev.yaml:7:12
shop.greeting    Hello from dev         application-dev.yaml:4:13
shop.name        Corner shop            application.yaml:7:9
shop.public-url  http://localhost:8080  application.yaml:8:15
```

The keys of Tenon itself and of its modules are in the
[configuration reference](../reference/configuration).

## Full code

::: details main.go
<<< @/code/examples/configuration/main.go
:::

::: details config/application.yaml
<<< @/code/examples/configuration/config/application.yaml
:::

::: details config/application-dev.yaml
<<< @/code/examples/configuration/config/application-dev.yaml
:::

::: details config/application-prod.yaml
<<< @/code/examples/configuration/config/application-prod.yaml
:::
