package main

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/smxgit/tenon/internal/ci"
	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/sign"
)

// signer is the key a release signs with, and the ring it belongs to.
type signer struct {
	key  *sign.PrivateKey
	ring []byte // tenon.pub as committed
	// cosign is the cosign command when release.signing.sigstore is set.
	cosign string
}

// takeSigningKey reads RELEASE_SIGNING_KEY and removes it from the
// environment, so that no command tenon runs sees it: go run of the
// application for tenon doctor, go vet, go test, govulncheck, cosign.
func takeSigningKey() string {
	v := os.Getenv(ci.SigningKeyVar)
	os.Unsetenv(ci.SigningKeyVar)
	return v
}

// signingKey reads the key of a project that signs its releases: from
// keyFile, else keyText, the content of RELEASE_SIGNING_KEY. nil when the
// project does not sign. The key must be in the ring of
// release.signing.public-key, and not retired.
func signingKey(p *project.Project, keyFile, keyText string) (*signer, error) {
	if p.Signing.PublicKey == "" {
		return nil, nil
	}
	ringPath := filepath.Join(p.Dir, filepath.FromSlash(p.Signing.PublicKey))
	ringText, err := os.ReadFile(ringPath)
	if err != nil {
		return nil, fmt.Errorf("release.signing.public-key: %w", err)
	}
	ring, err := sign.ParseRing(ringText)
	if err != nil {
		return nil, err
	}
	var text []byte
	switch {
	case keyFile != "":
		if text, err = os.ReadFile(keyFile); err != nil {
			return nil, fmt.Errorf("--key: %w", err)
		}
	case keyText != "":
		text = []byte(keyText)
	default:
		return nil, fmt.Errorf("%s: releases are signed (release.signing): give the key with --key <file> or the %s variable", project.FileName, ci.SigningKeyVar)
	}
	k, err := sign.ParsePrivate(text)
	if err != nil {
		return nil, err
	}
	pub, ok := ring.Find(k.ID)
	if !ok {
		return nil, fmt.Errorf("the signing key %s is not in %s", k.ID, p.Signing.PublicKey)
	}
	if !pub.Retired.IsZero() {
		return nil, fmt.Errorf("the signing key %s was retired on %s in %s: sign with the current key", k.ID, pub.Retired.Format("2006-01-02"), p.Signing.PublicKey)
	}
	s := &signer{key: k, ring: ringText}
	if p.Signing.Sigstore {
		if s.cosign, err = exec.LookPath("cosign"); err != nil {
			return nil, fmt.Errorf("release.signing.sigstore: cosign is not on the PATH: %w", err)
		}
	}
	return s, nil
}

// runCosign runs cosign with args, its output to stderr.
func (s *signer) runCosign(ctx context.Context, stderr io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, s.cosign, args...)
	cmd.Stdout, cmd.Stderr = stderr, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("cosign %s: %w", args[0], err)
	}
	return nil
}

// sigstoreSums signs SHA256SUMS with cosign when Sigstore is on, and
// returns the bundle's path, or "".
func (s *signer) sigstoreSums(ctx context.Context, outDir string, stderr io.Writer) (string, error) {
	if s.cosign == "" {
		return "", nil
	}
	bundle := filepath.Join(outDir, "SHA256SUMS.cosign.bundle")
	return bundle, s.runCosign(ctx, stderr, "sign-blob", "--yes", "--bundle", bundle, filepath.Join(outDir, "SHA256SUMS"))
}

// sigstoreImage signs the pushed image index with cosign when Sigstore
// is on.
func (s *signer) sigstoreImage(ctx context.Context, image string, stderr io.Writer) error {
	if s.cosign == "" {
		return nil
	}
	return s.runCosign(ctx, stderr, "sign", "--yes", image)
}

// writeSignature signs msg for context and writes the signature to path.
func (s *signer) writeSignature(path, context string, msg []byte, payload bool) error {
	sig, err := s.key.Sign(context, msg)
	if err != nil {
		return err
	}
	if payload {
		sig.Payload = string(msg)
	}
	b, err := json.Marshal(sig, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// imagePayload is what the signature of an image index signs.
func imagePayload(repository, digest string) []byte {
	return []byte("tenon-image-signature v1\n" + repository + "@" + digest + "\n")
}

// signImage writes the signature of the image index under repository to
// <name>_<ver>_image.sig and returns its path.
func (s *signer) signImage(outDir, name, version, repository, digest string) (string, error) {
	path := filepath.Join(outDir, fmt.Sprintf("%s_%s_image.sig", name, strings.TrimPrefix(version, "v")))
	return path, s.writeSignature(path, sign.ContextImage, imagePayload(repository, digest), true)
}

// signSums writes SHA256SUMS.sig and a copy of the keyring into outDir and
// returns their paths.
func (s *signer) signSums(outDir string) ([]string, error) {
	sums, err := os.ReadFile(filepath.Join(outDir, "SHA256SUMS"))
	if err != nil {
		return nil, err
	}
	sig := filepath.Join(outDir, "SHA256SUMS.sig")
	pub := filepath.Join(outDir, ringFile)
	return []string{sig, pub}, errors.Join(
		s.writeSignature(sig, sign.ContextSums, sums, false),
		os.WriteFile(pub, s.ring, 0o644))
}
