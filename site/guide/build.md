# Build and release

A Tenon application ships as **one binary**: its configuration files,
templates, static files and migrations are embedded. `tenon build` makes
that binary; `tenon release` makes everything a release needs from it.

## tenon build

```sh
go tool tenon build
```

```text
dist/darwin_arm64/shop  13.3 MB  (budget 40.0 MB)
```

The binary is static (no cgo), stripped, and **reproducible**: the same
commit gives the same bytes, so anyone can check that a binary comes
from its sources. `--target linux/arm64` builds for another platform
from any machine.

## tenon.yaml

`tenon.yaml`, at the root of the module, says what to build and what to
make of it. It is optional for `tenon build`.

```yaml
build:
  max-size: 40MB # tenon build fails above
  targets: [linux/amd64, linux/arm64]
  outputs:
    archives: { formats: [tar.gz] }
    image: { repository: registry.example.com/shop, platforms: [linux/amd64, linux/arm64] }
    deploy: [kustomize, compose, systemd]
release:
  url: https://example.com/shop/releases/{{version}}
  signing:
    public-key: tenon.pub
```

| Key | |
| --- | --- |
| `build.main` | the main package, `.` by default |
| `build.targets` | `os/arch[/variant]`: linux, darwin, windows, freebsd… |
| `build.tags`, `build.tzdata` | build tags; `tzdata: true` embeds the time zone database |
| `outputs.archives` | `tar.gz` and `zip` archives of each binary |
| `outputs.image` | an OCI image of the linux targets, see [Containers](./containers) |
| `outputs.dockerfile` | a Dockerfile, for those who build their image themselves |
| `outputs.packages` | `deb`, `rpm` and `apk` packages, with a service (`service: true`): systemd, OpenRC for `apk` |
| `outputs.installers` | `homebrew`, `scoop` and `winget` manifests |
| `outputs.deploy` | `kustomize`, `helm`, `compose`, `systemd` and `launchd` files |
| `release.signing` | the signature of the release, see [Supply chain](./supply-chain) |

## tenon release

On a clean checkout of a tag:

```sh
go tool tenon release --key tenon.key
```

`--key` (or the `RELEASE_SIGNING_KEY` variable) is needed with
`release.signing`. It runs `tenon audit` first, then writes in `dist/`
(here a run with `--offline`, which skips the network checks of the
audit):

```text
dist/shop_0.1.0_linux_amd64.tar.gz  5.9 MB
dist/shop_0.1.0_linux_arm64.tar.gz  5.4 MB
dist/shop_0.1.0_image_linux_amd64.tar  6.0 MB
dist/shop_0.1.0_image_linux_arm64.tar  5.5 MB
dist/shop_0.1.0_deploy.tar.gz  2.5 KB
dist/shop_0.1.0_linux_amd64.cdx.json  8.6 KB
dist/shop_0.1.0_linux_amd64.spdx.json  12.1 KB
dist/shop_0.1.0_linux_arm64.cdx.json  8.6 KB
dist/shop_0.1.0_linux_arm64.spdx.json  12.1 KB
dist/shop_0.1.0.intoto.json  2.3 KB
dist/image/
dist/deploy/
dist/SHA256SUMS  964 B
dist/SHA256SUMS.sig  4.6 KB
dist/tenon.pub  2.7 KB
dist/shop_0.1.0_image.sig  4.7 KB
```

- an archive per target, and the sums of every file in `SHA256SUMS`;
- the image, as an OCI layout in `dist/image` and a `docker load`
  archive per platform;
- the deployment files in `dist/deploy`, also bundled as a `tar.gz`;
- an SBOM per target, CycloneDX and SPDX: the exact modules in the
  binary;
- a provenance (`.intoto.json`): the files built, the tag, the digest of
  `tenon.yaml`, and the versions of Go and Tenon used;
- with `release.signing`, the signature of `SHA256SUMS` and of the
  image.

`--push` pushes the image to `outputs.image.repository`, with the SBOM
of each platform attached (credentials in `OCI_USERNAME` and
`OCI_PASSWORD`, or the Docker configuration). No Docker is needed to
build or push the image.

## tenon ci

`tenon ci` is the whole pipeline, the same in a CI and on your machine:
`generate --check`, `go vet`, `go test -race` with coverage and JUnit
reports, `tenon audit`, `tenon build` for each target; and on a tag in
a CI, `tenon release`, the image pushed and the release published on
GitHub, GitLab or Forgejo/Gitea.

```sh
go tool tenon ci init --platform <name>
```

writes the CI file of a platform, which only runs `go tool tenon ci`:
`github`, `gitlab`, `forgejo`, `bitbucket`, `azure`, `jenkins`,
`circleci`, `woodpecker`, or `shell` for a plain script. Only GitHub,
GitLab and Forgejo/Gitea get the release published; elsewhere it stays
in `dist/`.
