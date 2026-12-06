# 0016 — CI and publishing

## Status

Accepted.

## Context

A release must come out the same from every forge, and a pipeline must
mean the same thing on a laptop and in CI (design:
`docs/superpowers/specs/2026-12-06-v0.6-build-distribution-design.md`).
CI files usually grow into programs of their own, written once per
platform; release tools (GoReleaser, forge CLIs) are external
dependencies, and the root module has none. Tenon must not assume a
forge, a CI platform or a cloud.

## Decision

- **The pipeline is `tenon ci`**, a command of the CLI; CI files only run
  `go tool tenon ci` after a full checkout with tags. Steps, stopping at
  the first failure: `tenon generate --check`, `go vet`, `go test` (with
  `-race` when cgo and a C compiler are there) with JUnit and Cobertura
  reports in `dist/reports`, the `tenon audit` placeholder, `tenon build`
  of each target with `build.max-size`. On a tag in CI, the build step is
  replaced by `tenon release`, the image push and the publishing.
- **The CI environment is normalized** from the variables each platform
  sets (`internal/ci`): tag, branch, commit, repository, forge URLs,
  token, registry. Forgejo and Gitea are tested before GitHub, whose
  variables they also set. Bitbucket, Azure Pipelines, Jenkins, CircleCI
  and Woodpecker are detected; their releases stay in `dist/`. Outside CI,
  `tenon ci` never releases: the tag comes only from CI variables.
- **Publishing goes through each forge's HTTP API** (`internal/forge`):
  GitHub Releases, GitLab generic packages linked from a release,
  Forgejo/Gitea releases with attachments. A release is created once per
  tag; a re-run uploads only the missing assets. An asset the forge
  renames is an error, since `SHA256SUMS` and the manifests name it.
- **Tokens stay where they belong.** The forge token is sent only to the
  forge's API host (and `uploads.github.com` for github.com), redirects
  included. The forge's registry credentials go only to that registry,
  and `OCI_USERNAME`/`OCI_PASSWORD` win. GitHub uses `GITHUB_TOKEN`
  (`contents: write`, `packages: write`), GitLab the job token, Forgejo a
  repository secret `RELEASE_TOKEN` (names starting with `FORGEJO_` are
  reserved), since its automatic token cannot
  push packages.
- **`release.url` is optional.** `tenon ci` derives it from the forge
  (the release download URL, or the GitLab generic package); `tenon
  release --release-url` gives it by hand. Installers without one fail at
  release, not at load.
- **Release assets** are the archives, packages, image archives,
  `SHA256SUMS`, and two bundles, `<name>_<version>_installers.tar.gz` and
  `_deploy.tar.gz`, listed in `SHA256SUMS`.
- **`tenon ci init --platform <name>`** writes the CI file once: GitHub,
  GitLab, Forgejo, Bitbucket, Azure Pipelines, Jenkins, CircleCI,
  Woodpecker, or a shell script.

## Consequences

- A failing pipeline is reproduced with `go tool tenon ci` on a laptop.
- Changing CI platform is one `tenon ci init`; the pipeline does not move.
- Adding a forge is a `Publisher` and its detection; no other change.
- Tenon knows the release APIs of three forges, and follows their
  changes. Platforms without a publisher keep their release in `dist/`
  for the CI's own artifact storage.
