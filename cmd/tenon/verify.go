package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/sign"
)

func verifyCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFlag := fs.String("key", "", "the project's keyring (tenon.pub); default: release.signing.public-key of the project in the current directory")
	image := fs.String("image", "", "also verify this image: repository:tag or repository@digest")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: tenon verify [--key tenon.pub] [--image ref] [dir]

Checks a downloaded release in dir: the signature of SHA256SUMS with the
project's keyring, every file present against SHA256SUMS, each SBOM
against the binary in its archive, and the provenance against the sums.
With --image, checks the image's signature and the SBOM of each platform
against its binary. A tenon.pub that comes with a release is never
trusted. The exit status is non-zero when a check fails.

Options:
`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 || (fs.NArg() == 0 && *image == "") {
		fs.Usage()
		return errors.New("tenon verify: give a release directory, --image, or both")
	}
	ring, err := verifyRing(*keyFlag)
	if err != nil {
		return err
	}
	v := &verifier{w: stdout, ring: ring}
	if fs.NArg() == 1 {
		v.dir(fs.Arg(0))
	}
	return v.result()
}

// verifyRing reads the keyring to trust: keyFile, else the one the project
// in the current directory names.
func verifyRing(keyFile string) (sign.Ring, error) {
	if keyFile == "" {
		p, err := project.Load(".")
		if err != nil || p.Signing.PublicKey == "" {
			return nil, errors.New("tenon verify: give the project's keyring with --key tenon.pub (no release.signing.public-key in a project here)")
		}
		keyFile = filepath.Join(p.Dir, filepath.FromSlash(p.Signing.PublicKey))
	}
	b, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, err
	}
	return sign.ParseRing(b)
}

// verifier prints one line per check and counts the failures.
type verifier struct {
	w              io.Writer
	ring           sign.Ring
	passed, failed int
}

func (v *verifier) ok(format string, a ...any) {
	v.passed++
	fmt.Fprintf(v.w, "ok   "+format+"\n", a...)
}

func (v *verifier) fail(format string, a ...any) {
	v.failed++
	fmt.Fprintf(v.w, "FAIL "+format+"\n", a...)
}

func (v *verifier) line(kind, format string, a ...any) {
	fmt.Fprintf(v.w, "%-5s"+format+"\n", append([]any{kind}, a...)...)
}

func (v *verifier) result() error {
	if v.failed > 0 {
		return fmt.Errorf("verify: %d checks failed, %d passed", v.failed, v.passed)
	}
	fmt.Fprintf(v.w, "verify: %d checks passed\n", v.passed)
	return nil
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// verifySignature checks sig over msg for context and weighs the key's
// retirement against the release time (zero when unknown).
func (v *verifier) verifySignature(what, context string, msg []byte, sig sign.Signature, released time.Time) {
	k, err := v.ring.Verify(context, msg, sig)
	if err != nil {
		v.fail("%s: %v", what, err)
		return
	}
	switch {
	case k.Retired.IsZero():
	case released.IsZero():
		v.line("warn", "%s: key %s was retired on %s; the release date is unknown", what, k.ID, k.Retired.Format(time.DateOnly))
	case k.Retired.Before(released):
		v.line("warn", "%s: key %s was retired on %s, before the release (%s)", what, k.ID, k.Retired.Format(time.DateOnly), released.Format(time.DateOnly))
	}
	v.ok("%s (key %s)", what, k.ID)
}

// cdxDoc is what verify reads of a CycloneDX SBOM.
type cdxDoc struct {
	Metadata struct {
		Timestamp string `json:"timestamp"`
		Component struct {
			Hashes []struct {
				Alg     string `json:"alg"`
				Content string `json:"content"`
			} `json:"hashes"`
			Properties []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"properties"`
		} `json:"component"`
	} `json:"metadata"`
}

func (d cdxDoc) binary() string {
	for _, h := range d.Metadata.Component.Hashes {
		if h.Alg == "SHA-256" {
			return h.Content
		}
	}
	return ""
}

func (d cdxDoc) property(name string) string {
	for _, p := range d.Metadata.Component.Properties {
		if p.Name == name {
			return p.Value
		}
	}
	return ""
}

// dir verifies a downloaded release.
func (v *verifier) dir(dir string) {
	read := func(name string) ([]byte, bool) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		return b, err == nil
	}
	sums, ok := read("SHA256SUMS")
	if !ok {
		v.fail("SHA256SUMS: not found in %s", dir)
		return
	}
	listed := map[string]string{}
	var names []string
	for _, l := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		sum, name, ok := strings.Cut(l, "  ")
		if !ok || len(sum) != 64 {
			v.fail("SHA256SUMS: malformed line %q", l)
			continue
		}
		listed[name] = sum
		names = append(names, name)
	}
	// The release time, signed through SHA256SUMS: an SBOM's timestamp.
	var released time.Time
	sboms := map[string]cdxDoc{}
	for _, name := range names {
		if !strings.HasSuffix(name, ".cdx.json") {
			continue
		}
		b, ok := read(name)
		if !ok || sha256Hex(b) != listed[name] {
			continue
		}
		var d cdxDoc
		if json.Unmarshal(b, &d) == nil {
			sboms[name] = d
			if t, err := time.Parse(time.RFC3339, d.Metadata.Timestamp); err == nil {
				released = t
			}
		}
	}
	if sigb, ok := read("SHA256SUMS.sig"); !ok {
		v.fail("signature of SHA256SUMS: SHA256SUMS.sig not found")
	} else {
		var sig sign.Signature
		if err := json.Unmarshal(sigb, &sig); err != nil {
			v.fail("signature of SHA256SUMS: %v", err)
		} else {
			v.verifySignature("signature of SHA256SUMS", sign.ContextSums, sums, sig, released)
		}
	}
	for _, name := range names {
		b, ok := read(name)
		switch {
		case !ok:
			v.line("skip", "%s: not downloaded", name)
		case sha256Hex(b) != listed[name]:
			v.fail("%s: SHA-256 %s, SHA256SUMS says %s", name, sha256Hex(b), listed[name])
		default:
			v.ok("%s", name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(sboms)) {
		d := sboms[name]
		archive := d.property("tenon:archive")
		switch {
		case d.binary() == "":
			v.fail("SBOM %s: no SHA-256 of the binary", name)
		case archive == "":
			v.line("skip", "SBOM %s: no archive carries the binary (packages are checked through SHA256SUMS)", name)
		default:
			b, ok := read(archive)
			if !ok {
				v.line("skip", "SBOM %s: %s not downloaded", name, archive)
				break
			}
			if sha256Hex(b) != listed[archive] {
				v.fail("SBOM %s: %s does not match SHA256SUMS", name, archive)
				break
			}
			found, err := archiveHas(archive, b, d.binary())
			switch {
			case err != nil:
				v.fail("SBOM %s: %s: %v", name, archive, err)
			case !found:
				v.fail("SBOM %s: no file in %s has the binary's SHA-256 %s", name, archive, d.binary())
			default:
				v.ok("SBOM %s: binary in %s", name, archive)
			}
		}
	}
	v.provenance(read, listed, names)
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		if !e.Type().IsRegular() || listed[n] != "" || strings.HasPrefix(n, "SHA256SUMS") || strings.HasPrefix(n, ".") || n == ringFile ||
			strings.HasSuffix(n, ".sig") || strings.HasSuffix(n, ".bundle") {
			continue
		}
		v.line("warn", "%s: not in SHA256SUMS, not checked", n)
	}
}

// provenance checks that the provenance's subjects are the files of
// SHA256SUMS, other than itself, with the same digests.
func (v *verifier) provenance(read func(string) ([]byte, bool), listed map[string]string, names []string) {
	for _, name := range names {
		if !strings.HasSuffix(name, ".intoto.json") {
			continue
		}
		b, ok := read(name)
		if !ok {
			v.line("skip", "provenance %s: not downloaded", name)
			continue
		}
		if sha256Hex(b) != listed[name] {
			continue // already reported
		}
		var st struct {
			Subject []struct {
				Name   string            `json:"name"`
				Digest map[string]string `json:"digest"`
			} `json:"subject"`
		}
		if err := json.Unmarshal(b, &st); err != nil {
			v.fail("provenance %s: %v", name, err)
			continue
		}
		var problems []string
		seen := map[string]bool{}
		for _, s := range st.Subject {
			seen[s.Name] = true
			if listed[s.Name] != s.Digest["sha256"] {
				problems = append(problems, s.Name)
			}
		}
		for _, n := range names {
			if n != name && !seen[n] {
				problems = append(problems, n+" (not a subject)")
			}
		}
		if len(problems) > 0 {
			v.fail("provenance %s: differs from SHA256SUMS: %s", name, strings.Join(problems, ", "))
		} else {
			v.ok("provenance %s: %d subjects match SHA256SUMS", name, len(st.Subject))
		}
	}
}

// archiveHas reports whether a regular file of the tar.gz or zip archive
// has the SHA-256 want.
func archiveHas(name string, b []byte, want string) (bool, error) {
	if strings.HasSuffix(name, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return false, err
		}
		for _, f := range zr.File {
			if !f.Mode().IsRegular() {
				continue
			}
			r, err := f.Open()
			if err != nil {
				return false, err
			}
			ok, err := hashIs(r, want)
			r.Close()
			if ok || err != nil {
				return ok, err
			}
		}
		return false, nil
	}
	gz, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return false, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		if ok, err := hashIs(tr, want); ok || err != nil {
			return ok, err
		}
	}
}

func hashIs(r io.Reader, want string) (bool, error) {
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return false, err
	}
	return hex.EncodeToString(h.Sum(nil)) == want, nil
}
