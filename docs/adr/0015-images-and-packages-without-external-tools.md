# 0015 — Images and packages without external tools

## Status

Accepted. The packages part arrives with the next v0.6 change.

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

## Consequences

- No Docker, Buildah or other tool is needed to publish an image.
- The CA bundle is as fresh as the Tenon release that built the image.
- Base image configuration fields Tenon does not know (health checks,
  ONBUILD) are dropped.
