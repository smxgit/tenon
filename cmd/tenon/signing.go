package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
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
}

// signingKey reads the key of a project that signs its releases: from
// keyFile, else from RELEASE_SIGNING_KEY. nil when the project does not
// sign. The key must be in the ring of release.signing.public-key, and
// not retired.
func signingKey(p *project.Project, keyFile string) (*signer, error) {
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
	case os.Getenv(ci.SigningKeyVar) != "":
		text = []byte(os.Getenv(ci.SigningKeyVar))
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
	return &signer{key: k, ring: ringText}, nil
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
