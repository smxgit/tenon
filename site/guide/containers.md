# Containers

`tenon release` builds the container image itself, with no Docker and no
Dockerfile: the binary on an empty base, so the image holds nothing an
attacker could use.

## The image

Set `build.outputs.image` in `tenon.yaml` (see [Build and
release](./build#tenon-yaml)). The image of each linux target has:

| | |
| --- | --- |
| Base | `scratch` (empty); another base must be pinned by digest (`image@sha256:…`) so that releases stay reproducible |
| Files | the binary in `/app/`, CA certificates (a Mozilla bundle Tenon pins), `/tmp`, and `/data` writable by the user |
| User | `65532:65532`, never root |
| Working directory | `/data`, where a SQLite database can live |
| Environment | `TENON_PROFILE=prod` |
| Port | `8080`; the management port (`/livez`, `/readyz`) is yours to publish to the probes only |
| Tags | the version and `latest`, or `tags:` |

Try it without a registry:

```sh
docker load -i dist/shop_0.1.0_image_linux_amd64.tar
```

`tenon release --push` pushes it with the SBOM of each platform
attached. To build the image yourself instead, `outputs.dockerfile`
writes a Dockerfile that builds the same image from the binaries of
`dist/`.

## Deployment files

`outputs.deploy` writes ready-to-adapt files in `dist/deploy`:
`compose`, `kustomize` (a base and `dev`/`prod` overlays), `helm`,
`systemd` and `launchd`. The Kubernetes ones (`kustomize`, `helm`)
follow every rule below; the others follow most of them, and the list
says where to complete them.

- **Migrations first, with the application's binary**:
  `TENON_MIGRATE=up` runs them and exits: an init container in
  Kubernetes, a service the application waits for in Compose. A systemd
  unit has no such step: add
  `ExecStartPre=/usr/bin/env TENON_MIGRATE=up /usr/local/bin/shop`. The
  database's migration lock lets several instances start at once.
- **Probes on the management port**: `/livez` for liveness, `/readyz`
  for readiness. In a container, set `management.addr: ":9090"` (the
  default listens on loopback only), and do not publish that port to
  the public.
- **A grace period longer than the shutdown**: `server.shutdown`'s
  `drain-delay` plus twice `timeout` at worst (the requests in flight,
  then the components), so that nothing is cut short.
- **Locked down**: a non-root user and a read-only root file system
  everywhere. Kubernetes also drops every capability and privilege
  escalation, and mounts secrets as files in `/run/secrets`; systemd
  hardens the unit and reads `TENON_` variables from
  `/etc/<name>/<name>.env`. Compose has no health check: add one if you
  need it.

The Compose file, for instance:

```yaml
services:
  app:
    image: registry.example.com/shop:v0.1.0
    restart: unless-stopped
    user: "65532:65532"
    read_only: true
    tmpfs: [/tmp]
    ports: ["8080:8080"]
    environment:
      TENON_PROFILE: prod
      TENON_DATASOURCE_URL: sqlite:/data/shop.db
    volumes: ["data:/data"]
    depends_on:
      migrate: { condition: service_completed_successfully }
  migrate:
    image: registry.example.com/shop:v0.1.0
    user: "65532:65532"
    read_only: true
    tmpfs: [/tmp]
    environment:
      TENON_PROFILE: prod
      TENON_MIGRATE: up
      TENON_DATASOURCE_URL: sqlite:/data/shop.db
    volumes: ["data:/data"]
volumes:
  data: {}
```

Without containers, `packages` install the binary with a service: a
hardened systemd unit for `deb` and `rpm`, an OpenRC script for `apk`.
`deploy: [systemd]` writes the same unit for a manual install.
