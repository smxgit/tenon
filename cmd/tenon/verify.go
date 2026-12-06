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

	"github.com/smxgit/tenon/internal/oci"
	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/sbom"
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
	var inspected []string
	if fs.NArg() == 1 {
		inspected = append(inspected, fs.Arg(0))
	}
	ring, ringPath, err := verifyRing(*keyFlag, inspected)
	if err != nil {
		return err
	}
	v := &verifier{w: stdout, ring: ring, signed: map[string]signedSBOM{}}
	ids := make([]string, len(ring))
	for i, k := range ring {
		ids[i] = k.ID
	}
	v.line("info", "keyring %s: keys %s", ringPath, strings.Join(ids, ", "))
	if fs.NArg() == 1 {
		v.dir(fs.Arg(0))
	}
	if *image != "" {
		v.image(ctx, *image)
	}
	return v.result()
}

// verifyRing reads the keyring to trust: keyFile, else the one the project
// in the current directory names, unless that project is inside one of
// the directories being verified: a release could ship its own.
func verifyRing(keyFile string, inspected []string) (sign.Ring, string, error) {
	if keyFile == "" {
		p, err := project.Load(".")
		if err != nil || p.Signing.PublicKey == "" {
			return nil, "", errors.New("tenon verify: give the project's keyring with --key tenon.pub (no release.signing.public-key in a project here)")
		}
		proj := realPath(p.Dir)
		for _, d := range inspected {
			if rel, err := filepath.Rel(realPath(d), proj); err == nil && (rel == "." || filepath.IsLocal(rel)) {
				return nil, "", fmt.Errorf("tenon verify: the project here is inside %s, the release being verified, whose keyring is not trusted: give the project's keyring with --key", d)
			}
		}
		keyFile = filepath.Join(p.Dir, filepath.FromSlash(p.Signing.PublicKey))
	}
	b, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, "", err
	}
	ring, err := sign.ParseRing(b)
	return ring, keyFile, err
}

// realPath is the absolute path of p with its links resolved.
func realPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

// signedSBOM is a CycloneDX SBOM of a release directory, signed through
// SHA256SUMS.
type signedSBOM struct {
	name string
	data []byte
}

// verifier prints one line per check and counts the failures.
type verifier struct {
	w              io.Writer
	ring           sign.Ring
	passed, failed int
	// signed are the signed SBOMs of the release directory, by target:
	// the SBOM referrers of an image are compared with them.
	signed map[string]signedSBOM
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
func (v *verifier) verifySignature(what, context string, msg []byte, sig sign.Signature, released time.Time) bool {
	k, err := v.ring.Verify(context, msg, sig)
	if err != nil {
		v.fail("%s: %v", what, err)
		return false
	}
	switch {
	case k.Retired.IsZero():
	case released.IsZero():
		v.line("warn", "%s: key %s was retired on %s; the release date is unknown", what, k.ID, k.Retired.Format(time.DateOnly))
	case k.Retired.Before(released):
		v.line("warn", "%s: key %s was retired on %s, before the release (%s)", what, k.ID, k.Retired.Format(time.DateOnly), released.Format(time.DateOnly))
	}
	v.ok("%s (key %s)", what, k.ID)
	return true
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
	// read reads a regular file of dir: a link or a device is not read.
	read := func(name string) ([]byte, bool) {
		path := filepath.Join(dir, name)
		if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
			return nil, false
		}
		b, err := os.ReadFile(path)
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
		if !plainName(name) {
			v.fail("%s: not a plain file name", name)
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
			if v.verifySignature("signature of SHA256SUMS", sign.ContextSums, sums, sig, released) {
				for _, name := range slices.Sorted(maps.Keys(sboms)) {
					if t := sboms[name].property("tenon:target"); t != "" {
						b, _ := read(name)
						v.signed[t] = signedSBOM{name, b}
					}
				}
			}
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
		case !plainName(archive) || listed[archive] == "":
			v.fail("SBOM %s: archive %q is not a file of SHA256SUMS", name, archive)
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
	// Every other file fails: nobody signed it.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		switch {
		case e.IsDir():
			v.line("info", "%s/: a directory, not checked", n)
		case !e.Type().IsRegular():
			v.fail("%s: a link or special file, not checked", n)
		case listed[n] != "" || n == "SHA256SUMS" || n == "SHA256SUMS.sig" || n == ringFile:
		case n == "SHA256SUMS.cosign.bundle":
			v.line("info", "%s: present, not checked (tenon trusts only the project key)", n)
		case strings.HasSuffix(n, "_image.sig"):
			v.line("info", "%s: the image's signature, checked by --image from the registry", n)
		case strings.HasPrefix(n, "."):
			v.line("info", "%s: hidden file, not checked", n)
		default:
			v.fail("%s: not in SHA256SUMS", n)
		}
	}
}

// plainName reports whether name is a file name of the release
// directory, not a path that leaves it.
func plainName(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, `/\`)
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

// image verifies an image: the signature of its index for its repository,
// and for each platform a CycloneDX SBOM naming a binary of the image.
func (v *verifier) image(ctx context.Context, image string) {
	ref, err := oci.ParseRef(image)
	if err != nil {
		v.fail("image: %v", err)
		return
	}
	client := oci.NewClient(ref.Registry)
	idx, manifests, err := client.Index(ctx, ref)
	if err != nil {
		v.fail("image %s: %v", image, err)
		return
	}
	repo := ref
	repo.Tag, repo.Digest = "", ""
	what := "signature of " + repoName(image) + "@" + idx.Digest
	var released time.Time
	type platformImage struct {
		target *oci.Descriptor
		img    *oci.Image
	}
	var images []platformImage
	for i, d := range manifests {
		if d.Platform == nil {
			continue
		}
		at := repo
		at.Digest = idx.Digest
		img, err := client.Pull(ctx, at, *d.Platform)
		if err != nil {
			v.fail("image for %s: %v", d.Platform, err)
			continue
		}
		if img.Manifest.Digest != d.Digest {
			v.fail("image for %s: manifest %s, the index names %s", d.Platform, img.Manifest.Digest, d.Digest)
			continue
		}
		if t := createdOf(img.Config.Data); !t.IsZero() {
			released = t
		}
		images = append(images, platformImage{&manifests[i], img})
	}
	v.imageSignature(ctx, client, repo, idx.Digest, what, released)
	for _, pi := range images {
		v.imageSBOM(ctx, client, repo, pi.target, pi.img)
	}
}

// repoName is an image reference without its tag and digest.
func repoName(image string) string {
	name, _, _ := strings.Cut(image, "@")
	if i := strings.LastIndexByte(name, ':'); i > strings.LastIndexByte(name, '/') {
		name = name[:i]
	}
	return name
}

// createdOf reads the org.opencontainers.image.created label of an image
// config: the commit time of the release.
func createdOf(config []byte) time.Time {
	var c struct {
		Config struct {
			Labels map[string]string `json:"Labels"`
		} `json:"config"`
	}
	if json.Unmarshal(config, &c, json.RejectUnknownMembers(false)) != nil {
		return time.Time{}
	}
	t, _ := time.Parse(time.RFC3339, c.Config.Labels["org.opencontainers.image.created"])
	return t
}

func (v *verifier) imageSignature(ctx context.Context, client *oci.Client, repo oci.Ref, digest, what string, released time.Time) {
	refs, err := client.Referrers(ctx, repo, digest)
	if err != nil {
		v.fail("%s: %v", what, err)
		return
	}
	why := "no signature referrer"
	for _, d := range refs {
		if d.ArtifactType != sign.ArtifactType && d.ArtifactType != sign.MediaType {
			continue
		}
		b, err := client.Artifact(ctx, repo, d.Digest)
		if err != nil {
			why = err.Error()
			continue
		}
		var sig sign.Signature
		if err := json.Unmarshal(b, &sig); err != nil {
			why = err.Error()
			continue
		}
		// The payload names the repository it was signed for: the same
		// registry and repository, and this index.
		lines := strings.Split(sig.Payload, "\n")
		if len(lines) != 3 || lines[0] != "tenon-image-signature v1" || lines[2] != "" {
			why = "unexpected payload"
			continue
		}
		signed, err := oci.ParseRef(lines[1])
		if err != nil || signed.Registry != repo.Registry || signed.Repository != repo.Repository || signed.Digest != digest {
			why = fmt.Sprintf("signed for %s", lines[1])
			continue
		}
		if _, err := v.ring.Verify(sign.ContextImage, []byte(sig.Payload), sig); err != nil {
			why = err.Error()
			continue
		}
		v.verifySignature(what, sign.ContextImage, []byte(sig.Payload), sig, released)
		return
	}
	v.fail("%s: %s", what, why)
}

func (v *verifier) imageSBOM(ctx context.Context, client *oci.Client, repo oci.Ref, d *oci.Descriptor, img *oci.Image) {
	what := "SBOM of " + d.Platform.String()
	refs, err := client.Referrers(ctx, repo, d.Digest)
	if err != nil {
		v.fail("%s: %v", what, err)
		return
	}
	for _, r := range refs {
		if r.ArtifactType != sbom.CycloneDXType {
			continue
		}
		b, err := client.Artifact(ctx, repo, r.Digest)
		if err != nil {
			v.fail("%s: %v", what, err)
			return
		}
		var doc cdxDoc
		if err := json.Unmarshal(b, &doc); err != nil || doc.binary() == "" {
			v.fail("%s: no SHA-256 of the binary", what)
			return
		}
		for _, l := range img.Layers {
			if ok, err := archiveHas("layer.tar.gz", l.Data, doc.binary()); err == nil && ok {
				switch s, ok := v.signed[d.Platform.String()]; {
				case !ok:
					v.ok("%s: binary in the image (unsigned SBOM)", what)
				case bytes.Equal(s.data, b):
					v.ok("%s: binary in the image, same as the signed %s", what, s.name)
				default:
					v.fail("%s: differs from the signed %s", what, s.name)
				}
				return
			}
		}
		v.fail("%s: no file of the image has the binary's SHA-256 %s", what, doc.binary())
		return
	}
	v.fail("%s: no SBOM referrer", what)
}
