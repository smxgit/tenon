# 0014 — `tenon build` and `tenon.yaml`

## Status

Accepted.

## Context

v0.6 ships applications: binaries, then archives, images and packages
(design: `docs/superpowers/specs/2026-12-06-v0.6-build-distribution-design.md`).
The architecture sketches the build as `CGO_ENABLED=0 go build -trimpath
-ldflags="-s -w -X main.version=$VERSION"`, configured by a `build`
section in `tenon.yaml`.

## Decision

- **`tenon.yaml`** at the module root holds build configuration (`name`,
  `build.main`, `max-size`, `tags`, `tzdata`, `targets`, `outputs`). It is
  read with the YAML subset of the configuration, strictly: an unknown key
  fails with its line. It is not runtime configuration: nothing in it
  reaches the application. Without it, `tenon build` uses defaults (the
  host, no budget); `tenon release` will require it.
- **The build** is `CGO_ENABLED=0 go build -trimpath -buildvcs=true -tags
  timetzdata -ldflags="-s -w -buildid=" -o dist/<os>_<arch>/<name>`.
  - An empty build id and `-trimpath` make the bytes depend on the sources
    only: two machines, or two directories, give the same binary.
  - `timetzdata` embeds the time zone database (about 450 kB), so times
    are right on `scratch` images and minimal hosts; `build.tzdata: false`
    leaves it out.
  - Targets may carry a variant: `linux/arm/v7` sets `GOARM`,
    `linux/amd64/v3` `GOAMD64`, `linux/arm64/v8.2` `GOARM64`.
- **The version comes from the VCS**, not from `-X main.version`: since
  Go 1.24 `go build` writes the module version from the git tag (a
  pseudo-version between tags, `+dirty` for modified files) into the
  binary. `tenon.Version()` reads it, and the OpenAPI document uses it
  unless `management.openapi.version` is set. Nothing to pass, and no
  variable in `main` to keep in sync. CI clones must fetch tags.
- **Size budget**: `build.max-size` (`25MB`, `24MiB`) fails the build
  when the binary is larger. `--size-report` builds with symbols in a
  temporary directory and sums `go tool nm -size` by package.

## Consequences

- An application built with `go build` without these flags still runs;
  `tenon build` is the reproducible, minimal way.
- A build from a directory that is not a git checkout has version
  `(devel)`; release builds run from a checkout of the tag.
