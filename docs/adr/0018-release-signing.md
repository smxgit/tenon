# 0018 — Release signing

## Status

Accepted.

## Context

v0.7 must ship releases that anyone can verify end to end with
`tenon verify` (design:
`docs/superpowers/specs/2026-12-06-v0.7-audit-supply-chain-design.md`).
The constraints:
- The root module has no dependency.
- Tenon assumes no forge, cloud or CI platform, so the trust cannot rest
  on an external identity provider.
- Releases live for years, which is longer than classical signatures may
  stay safe against quantum attacks.
- Keys get rotated, and an old release must still verify afterwards.

## Decision

- **The project owns a hybrid key.** It pairs an Ed25519 key with an
  ML-DSA-65 key (FIPS 204, `crypto/mldsa`), and a signature is valid
  only when both verify. Ed25519 is compact and well understood; ML-DSA
  keeps signatures safe if Ed25519 falls to a quantum computer.
- **Two text files, versioned by their first line.**
  - `tenon.key` (`tenon-signing-key v1`) holds the key id and the two
    seeds in base64. It is written with mode 0600, never overwritten,
    and added to `.gitignore`. In CI it is the `RELEASE_SIGNING_KEY`
    secret, which `tenon ci` removes from the environment of `go test`.
  - `tenon.pub` (`tenon-public-key v1`) is a keyring: one block per key
    (`key <id>`, `ed25519`, `ml-dsa-65`, optional `retired
    YYYY-MM-DD`). It is committed at the repository root and named by
    `release.signing.public-key`.

  The key id is the first 16 hex digits of the SHA-256 of the Ed25519
  public key followed by the ML-DSA-65 public key.
- **What is signed.**
  - **`SHA256SUMS`**, which lists the archives, packages, image archives,
    SBOMs, provenance and bundles, with the context
    `tenon-sha256sums-v1`. The signature goes in `SHA256SUMS.sig`.
  - **The image index**, through the payload
    `tenon-image-signature v1\n<repository>@<digest>\n` with the context
    `tenon-image-v1`. The signature is pushed as an OCI referrer of the
    index (`application/vnd.tenon.signature.v1+json`) and written as
    `<name>_<ver>_image.sig`.

  Ed25519 runs as Ed25519ctx and ML-DSA with a context string, so a
  signature made for one purpose never verifies for another. A
  signature is JSON naming its format, its key id and both signatures.
- **Where trust comes from.** `tenon verify` trusts the keyring the user
  gives (`--key`), or the one named in the current project. It never
  trusts a `tenon.pub` that comes with a release: that copy is shipped
  only for convenience.
- **Rotation.** `tenon keys rotate` dates the current key as retired and
  adds a new one. `tenon release` refuses to sign with a retired key.
  `tenon verify` accepts a retired key and warns when the key was
  retired before the release's commit date.
- **Sigstore is optional.** With `release.signing.sigstore: true`,
  `cosign` on the PATH also signs `SHA256SUMS` (its bundle ships beside
  it) and the image. This is the one exception to "only go and git" as
  external tools, and it is opt-in. `tenon verify` reports these
  signatures, but trusts only the project key.

## Consequences

- Any Go program can verify a release with the standard library alone;
  Tenon is not needed.
- A lost `tenon.key` cannot be recovered. The fix is a new key added
  with `tenon keys rotate`: older releases still verify with the old
  public key, which stays in the ring.
- A stolen key can sign until it is retired. `tenon verify` cannot tell
  a release signed with a stolen key before its retirement from a
  legitimate one.
- ML-DSA-65 signatures are about 3.3 KB and public keys about 2 KB. This
  is small beside the archives.
