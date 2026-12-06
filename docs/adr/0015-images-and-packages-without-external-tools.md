# 0015 — Images and packages without external tools

## Status

Accepted.

## Context

`tenon release` ships archives, an OCI image and OS packages (design:
`docs/superpowers/specs/2026-12-06-v0.6-build-distribution-design.md`).
The usual tools are Docker or Buildah for images, GoReleaser, ko and nfpm
for the rest: each is an external dependency, and the root module has
none. The architecture also decided that images are built without Docker.

## Decision

- **Everything is written in Go** under `internal/`: archives with
  `archive/tar`, `archive/zip` and `compress/gzip`; images as JSON and tar
  layers; registries through the OCI Distribution API over `net/http`.
- **Reproducible output.** One time is written everywhere:
  `SOURCE_DATE_EPOCH`, else the commit time. Entries are sorted, owners
  and modes fixed, JSON deterministic. Two runs on the same commit give
  the same bytes, binaries included. A release needs a clean checkout: a
  `+dirty` or unversioned binary is refused.
- **Images are `scratch` by default**, one layer per platform:
  - the binary at `/app/<name>`;
  - the Mozilla CA bundle as curl publishes it, pinned in the CLI by date
    and SHA-256 and cached in the user cache directory
    (`image.ca-certificates` gives another file, or `none`); a Tenon
    release refreshes the pin;
  - `/etc/passwd` and `/etc/group` with `nonroot` (65532), the user the
    image runs as; `/tmp`; and `/data`, writable, the working directory
    (a SQLite file goes there);
  - time zones are in the binary (`timetzdata`, ADR 0014).
  `image.base` puts the binary on another image instead. It must be pinned
  by digest (`name@sha256:…`), so that a release stays reproducible; the
  base image must match each platform, its os and architecture are checked.
- **Outputs.** An OCI layout in `dist/image`, and per platform a tar that
  `docker load` and `podman load` read (OCI layout plus `manifest.json`).
  `--push` sends blobs the registry lacks, the manifests, then the index
  under each tag of `image.tags` (`{{version}}` and `latest` by default).
- **Registry access**: Basic or Bearer token authentication from the
  `WWW-Authenticate` challenge. `OCI_USERNAME` and `OCI_PASSWORD` go to
  the registry of `image.repository` only, never to the registry of a base
  image; otherwise the `auths` of the Docker configuration for that host
  (no credential helpers). A pull whose credentials are refused retries
  anonymously. A token realm must be HTTPS. Not `TENON_*`: applications refuse unknown `TENON_`
  variables, and CI runs their tests in the same environment. Plain HTTP
  only for loopback registries.
- **A Dockerfile** (`dockerfile: true`) builds the same image with Docker
  from `dist/`, for teams that keep their own chain.

- **Packages** are written byte by byte: deb (an `ar` of `control.tar.gz`
  and `data.tar.gz`), rpm v4 (lead, signature header with digests and no
  GPG signature, header, gzip cpio), apk v2 unsigned (two concatenated gzip
  tars; `apk add --allow-untrusted`). They install `/usr/bin/<name>`, a
  system user `<name>`, `/var/lib/<name>` as its working directory and
  `/etc/<name>/<name>.env`, the service's environment: the application's
  `config/` is embedded in its binary, so the package configures it with
  `TENON_` variables. The file is kept on upgrades (deb conffile, rpm
  `%config(noreplace)`) and readable by root and the group only, since it
  holds secrets. A hardened systemd unit (an OpenRC script in the apk) is
  installed, not enabled: it needs its configuration first.
- **Package versions** keep each format's order: `v1.2.0-rc.1` is
  `1.2.0~rc.1` for deb and rpm and `1.2.0_rc1` for apk; packages exist for
  linux amd64, arm64, arm/v7 and 386.
- **Installer manifests** (Homebrew, Scoop, winget) point at `release.url`
  in `tenon.yaml` and the archives' digests; they are written to
  `dist/installers` and committed to a tap, bucket or winget-pkgs by hand.
- **Deployment manifests** (Kustomize base and overlays, a Helm chart,
  Compose, systemd, launchd) carry the hardening of the crud example.
  Migrations run in an init container, as in that example: a Kustomize
  Job could not be changed from one release to the next.

## Consequences

- No Docker, Buildah or other tool is needed to publish an image.
- The CA bundle is as fresh as the Tenon release that built the image.
- Base image configuration fields Tenon does not know (health checks,
  ONBUILD) are dropped.
