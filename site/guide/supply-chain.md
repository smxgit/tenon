# Supply chain

Whoever installs your application should be able to check that what
they run is what you released, built from your sources. Tenon signs
releases, describes their content, and checks both.

## The signing key

```sh
go tool tenon keys generate
```

```text
wrote tenon.key (private) and tenon.pub, key fab4d03f6324a37d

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

`tenon keys rotate` retires the keys of `tenon.pub` and adds a new one:
releases signed before stay verifiable, and new ones use the new key.
`generate` never replaces an existing key.

## What a release carries

With `release.signing` in `tenon.yaml`, `tenon release` (see [Build and
release](./build#tenon-release)) adds:

| File | |
| --- | --- |
| `SHA256SUMS` | the sum of every file of the release |
| `SHA256SUMS.sig` | its signature: one signature covers every file |
| `*.cdx.json`, `*.spdx.json` | the SBOMs: every module in each binary, with its version |
| `*.intoto.json` | the provenance: the files built, the tag, the digest of `tenon.yaml`, the versions of Go and Tenon |
| `*_image.sig` | the signature of the image, pushed next to it |

`release.signing.sigstore: true` also signs with cosign, for those who
check with Sigstore's tools.

## tenon verify

On a downloaded release:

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
