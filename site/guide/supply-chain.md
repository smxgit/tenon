# Supply chain

Whoever installs your application should be able to check that what
they run is what you released, built from your sources. Tenon signs
releases, describes their content, and checks both.

## The signing key

```sh
go tool tenon keys generate
```

```text
wrote tenon.key (private) and tenon.pub, key 761566318bfde2d5

Next:
  1. commit tenon.pub, and add to tenon.yaml:
       release: { signing: { public-key: tenon.pub } }
  2. store the content of tenon.key as the RELEASE_SIGNING_KEY secret of your
     CI, for tag pipelines only, and keep a copy offline;
  3. delete tenon.key from this machine.
```

A signature is a pair: Ed25519 and ML-DSA-65, a post-quantum algorithm.
Both must verify, so the release stays safe if either one is broken.
`tenon.key` is added to `.gitignore`; `tenon.pub`, the **keyring**, is
committed.

`tenon keys rotate` marks the keys of `tenon.pub` retired and adds a new
one, which signs from then on. A retired key still verifies: releases
signed before keep passing, and one dated after the retirement passes
with a warning. Rotation is therefore not revocation: if a key leaks,
remove it from `tenon.pub` by hand, knowing that the releases it signed
no longer verify. `generate` never replaces an existing key.

## What a release carries

Every release of `tenon release` (see [Build and
release](./build#tenon-release)) has:

| File | |
| --- | --- |
| `SHA256SUMS` | the sum of each archive, image, SBOM and provenance |
| `*.cdx.json`, `*.spdx.json` | the SBOMs: every module in each binary, with its version |
| `*.intoto.json` | the provenance: the files built, the tag, the digest of `tenon.yaml`, the versions of Go and Tenon |

With `release.signing` in `tenon.yaml`, it adds:

| File | |
| --- | --- |
| `SHA256SUMS.sig` | the signature of `SHA256SUMS`: one signature covers every file it lists |
| `*_image.sig` | the signature of the image, pushed next to it |
| `tenon.pub` | the keyring, for reference only (see below) |

The release needs the private key: `--key tenon.key`, or its content in
the `RELEASE_SIGNING_KEY` variable, as a CI gives a secret.

`release.signing.sigstore: true` also signs with cosign, for those who
check with Sigstore's tools.

## tenon verify

On a downloaded release, with the `tenon` command of the project's
version (`go install github.com/smxgit/tenon/cmd/tenon@<version>` for
someone without the project):

```sh
tenon verify --key tenon.pub shop-0.1.0/
```

```text
info keyring tenon.pub: keys 761566318bfde2d5
ok   signature of SHA256SUMS (key 761566318bfde2d5)
ok   shop_0.1.0.intoto.json
ok   shop_0.1.0_linux_amd64.tar.gz
…
ok   SBOM shop_0.1.0_linux_amd64.cdx.json: binary in shop_0.1.0_linux_amd64.tar.gz
ok   provenance shop_0.1.0.intoto.json: 9 subjects match SHA256SUMS
verify: 14 checks passed
```

It checks the signature of `SHA256SUMS`, each file against its sum, each
SBOM against the binary in its archive, and the provenance against the
sums. `--image registry.example.com/shop:v0.1.0` also checks the
image's signature and the SBOM of each platform against its binary. The
exit status is not zero when a check fails, so a deployment script can
stop there.

The keyring must come from somewhere you trust: your repository, or a
copy you kept. A `tenon.pub` that comes with the release is never
trusted, since whoever could change the release could change it too.

## Before the release

`tenon audit` (see [Audit](./audit)) checks the dependencies for known
vulnerabilities and their licences, and `tenon release` runs it first.
Vulnerabilities are found after a release too: `tenon audit --binary`
checks a shipped binary against today's vulnerability database, and the
SBOMs let any other tool do the same.
