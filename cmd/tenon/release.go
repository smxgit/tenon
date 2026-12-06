package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/smxgit/tenon/internal/audit"
	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/ci"
	"github.com/smxgit/tenon/internal/manifest"
	"github.com/smxgit/tenon/internal/oci"
	"github.com/smxgit/tenon/internal/pkg"
	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/release"
	"github.com/smxgit/tenon/internal/sbom"
	"github.com/smxgit/tenon/internal/sign"
)

func releaseCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon release", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the module of the application")
	out := fs.String("out", "dist", "the output directory, relative to the module; emptied first")
	push := fs.Bool("push", false, "push the image to build.outputs.image.repository")
	releaseURL := fs.String("release-url", "", "where the release files are downloaded, overriding release.url; {{version}} is the tag")
	skipAudit := fs.Bool("skip-audit", false, "do not run tenon audit first (printed)")
	offline := fs.Bool("offline", false, "audit without network: govulncheck and OSV become warnings")
	key := fs.String("key", "", "the signing key file (tenon.key), when release.signing is set; default: the RELEASE_SIGNING_KEY variable")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: tenon release [options]

Builds every target of tenon.yaml from a clean checkout and writes what
build.outputs asks for: archives and SHA256SUMS, the OCI image (a layout
in dist/image and a docker load archive per platform), a Dockerfile,
deb, rpm and apk packages, installer manifests (dist/installers) and
deployment manifests (dist/deploy), each also bundled as a tar.gz.
Every release has a CycloneDX and an SPDX SBOM per target and an
in-toto provenance (<name>_<version>.intoto.json), listed in SHA256SUMS.
With --push, the image goes to its registry, with the CycloneDX SBOM of
each platform as an OCI referrer (credentials: OCI_USERNAME and
OCI_PASSWORD, or the docker configuration).

Options:
`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return fmt.Errorf("tenon release: unexpected argument %q", fs.Arg(0))
	}
	o := releaseOptions{Dir: *dir, Out: *out, ReleaseURL: *releaseURL, Push: *push, Offline: *offline, Key: *key}
	if *skipAudit {
		o.SkipAudit = "--skip-audit"
	}
	_, err := runRelease(ctx, o, stdout, stderr)
	return err
}

// releaseOptions are the options of tenon release.
type releaseOptions struct {
	Dir, Out   string
	ReleaseURL string // overrides release.url when set
	// Version, when set, is the version the binaries must carry: the
	// tag a pipeline publishes under.
	Version string
	Push    bool
	// PushClient returns the client that pushes to a registry;
	// nil means oci.NewPushClient.
	PushClient func(registry string) *oci.Client
	// SkipAudit, when set, is why tenon audit does not run first; it is
	// printed. Offline audits without network.
	SkipAudit string
	Offline   bool
	// Env is the CI environment the provenance records; empty outside CI.
	Env ci.Env
	// Key is the signing key file; "" uses KeyText.
	Key string
	// KeyText is the content of the signing key; "" reads, and removes
	// from the environment, RELEASE_SIGNING_KEY.
	KeyText string
}

// releaseResult is what a release wrote.
type releaseResult struct {
	Project *project.Project
	Version string
	// Assets are the files to publish: those listed in SHA256SUMS, then
	// SHA256SUMS itself.
	Assets []string
}

// runRelease builds the release of the project in opts.Dir into its output
// directory and, with opts.Push, pushes the image.
func runRelease(ctx context.Context, opts releaseOptions, stdout, stderr io.Writer) (*releaseResult, error) {
	if opts.KeyText == "" {
		opts.KeyText = takeSigningKey()
	}
	p, err := project.Load(opts.Dir)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(p.Dir, project.FileName)); err != nil {
		return nil, fmt.Errorf("tenon release reads the targets and outputs of %s: %w", project.FileName, err)
	}
	o := p.Build.Outputs
	if len(o.Installers) > 0 {
		if opts.ReleaseURL != "" {
			p.ReleaseURL = opts.ReleaseURL
		}
		if p.ReleaseURL == "" {
			return nil, fmt.Errorf("%s: installers need release.url in tenon.yaml or --release-url, such as https://github.com/acme/shop/releases/download/{{version}}", project.FileName)
		}
	}
	if o.Packages != nil && !slices.ContainsFunc(p.Build.Targets, func(t project.Target) bool { _, ok := pkg.Arch("deb", t); return ok }) {
		return nil, fmt.Errorf("%s: build.outputs.packages: no linux target among amd64, arm64, arm/v7 and 386 in build.targets", project.FileName)
	}
	if opts.Push && o.Image == nil {
		return nil, errors.New("tenon release --push: tenon.yaml has no build.outputs.image")
	}
	outDir := opts.Out
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(p.Dir, outDir)
	}
	if err := build.CheckOut(p, outDir); err != nil {
		return nil, err
	}
	if o.Image != nil {
		ref, err := oci.ParseRef(o.Image.Repository)
		if err != nil {
			return nil, fmt.Errorf("%s: build.outputs.image.repository: %w", project.FileName, err)
		}
		if ref.Tag != "" || ref.Digest != "" {
			return nil, fmt.Errorf("%s: build.outputs.image.repository %q: leave the tag out, image.tags names them", project.FileName, o.Image.Repository)
		}
	}
	if !build.Owns(outDir) {
		return nil, fmt.Errorf("%s was not written by tenon build: move its files, or choose another --out", outDir)
	}
	signer, err := signingKey(p, opts.Key, opts.KeyText)
	if err != nil {
		return nil, err
	}
	if opts.SkipAudit != "" {
		fmt.Fprintf(stdout, "audit skipped: %s\n", opts.SkipAudit)
	} else if _, err := runAudit(ctx, auditOptions{Dir: p.Dir, Offline: opts.Offline}, stdout); err != nil {
		return nil, err
	}
	if err := os.RemoveAll(outDir); err != nil {
		return nil, err
	}

	bins, err := buildAll(ctx, p, outDir)
	if err != nil {
		return nil, err
	}
	version, err := release.VersionOf(bins[0].Path)
	if err != nil {
		return nil, err
	}
	if opts.Version != "" && opts.Version != version {
		return nil, fmt.Errorf("the binaries carry version %s, not the tag %s: tag the module root with a v-prefixed semantic version, one tag per commit", version, opts.Version)
	}
	mtime := release.Epoch(p.Dir)
	var shipped, written []string
	if o.Archives != nil {
		files, err := release.Archives(p, bins, version, mtime, outDir)
		if err != nil {
			return nil, err
		}
		shipped = append(shipped, files...)
	}
	archives := shipped
	if o.Packages != nil {
		files, err := writePackages(p, bins, version, mtime, outDir, stderr)
		if err != nil {
			return nil, err
		}
		shipped = append(shipped, files...)
	}
	var images []oci.Image
	var index oci.Blob
	if o.Image != nil {
		images, index, err = buildImage(ctx, p, bins, version, mtime)
		if err != nil {
			return nil, err
		}
		if err := scanImage(p, bins, outDir); err != nil {
			return nil, err
		}
		if err := oci.WriteLayout(filepath.Join(outDir, "image"), index, images, version); err != nil {
			return nil, err
		}
		written = append(written, filepath.Join(outDir, "image"))
		repoTag := o.Image.Repository + ":" + version
		for _, img := range images {
			var buf bytes.Buffer
			if err := oci.WriteDockerArchive(&buf, img, repoTag, mtime); err != nil {
				return nil, err
			}
			path := filepath.Join(outDir, fmt.Sprintf("%s_%s_image_%s.tar", p.Name, strings.TrimPrefix(version, "v"), img.Platform.Dir()))
			if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
				return nil, err
			}
			shipped = append(shipped, path)
		}
		if o.Dockerfile {
			if err := writeDockerfile(ctx, p, outDir); err != nil {
				return nil, err
			}
			written = append(written, filepath.Join(outDir, "Dockerfile"))
		}
	}
	if len(o.Installers) > 0 || len(o.Deploy) > 0 {
		dirs, err := writeManifests(p, bins, archives, version, outDir)
		if err != nil {
			return nil, err
		}
		written = append(written, dirs...)
		for _, d := range dirs {
			path := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s.tar.gz", p.Name, strings.TrimPrefix(version, "v"), filepath.Base(d)))
			if err := bundle(d, path, mtime); err != nil {
				return nil, err
			}
			shipped = append(shipped, path)
		}
	}
	if opts.Offline {
		fmt.Fprintln(stdout, "skipped the .vulns summaries (--offline)")
	} else {
		files, err := writeVulnSummaries(ctx, p, bins, version, outDir)
		if err != nil {
			return nil, err
		}
		shipped = append(shipped, files...)
	}
	sboms, err := writeSBOMs(ctx, p, bins, archives, mtime, outDir)
	if err != nil {
		return nil, err
	}
	shipped = append(shipped, sboms.Files...)
	prov, err := writeProvenance(p, bins, shipped, version, sboms.GoVersion, opts.Env, outDir)
	if err != nil {
		return nil, err
	}
	shipped = append(shipped, prov)
	if err := release.WriteSums(outDir, shipped); err != nil {
		return nil, err
	}
	written = append(written, filepath.Join(outDir, "SHA256SUMS"))
	var signatures []string
	var imageSig string
	if signer != nil {
		if signatures, err = signer.signSums(outDir); err != nil {
			return nil, err
		}
		written = append(written, signatures...)
		if o.Image != nil {
			if imageSig, err = signer.signImage(outDir, p.Name, version, o.Image.Repository, index.Digest); err != nil {
				return nil, err
			}
			signatures = append(signatures, imageSig)
			written = append(written, imageSig)
		}
		bundle, err := signer.sigstoreSums(ctx, outDir, stderr)
		if err != nil {
			return nil, err
		}
		if bundle != "" {
			signatures = append(signatures, bundle)
			written = append(written, bundle)
		}
	}
	for _, f := range append(shipped, written...) {
		rel, _ := filepath.Rel(p.Dir, f)
		if fi, err := os.Stat(f); err == nil && !fi.IsDir() {
			fmt.Fprintf(stdout, "%s  %s\n", rel, project.FormatSize(fi.Size()))
		} else {
			fmt.Fprintln(stdout, rel+string(filepath.Separator))
		}
	}
	if opts.Push {
		ref, err := oci.ParseRef(o.Image.Repository)
		if err != nil {
			return nil, err
		}
		var tags []string
		for _, t := range o.Image.Tags {
			tags = append(tags, strings.ReplaceAll(t, "{{version}}", version))
		}
		newClient := opts.PushClient
		if newClient == nil {
			newClient = oci.NewPushClient
		}
		client, repo := newClient(ref.Registry), ref
		if err := client.Push(ctx, ref, index, images, tags); err != nil {
			return nil, err
		}
		for _, t := range tags {
			fmt.Fprintf(stdout, "pushed %s:%s\n", o.Image.Repository, t)
		}
		for _, img := range images {
			cdx, ok := sboms.CycloneDX[img.Platform.String()]
			if !ok {
				continue
			}
			if err := client.PushReferrer(ctx, repo, sbomReferrer(cdx, img.Manifest), img.Manifest); err != nil {
				return nil, fmt.Errorf("SBOM of %s: %w", img.Platform, err)
			}
			fmt.Fprintf(stdout, "pushed sbom %s\n", img.Platform)
		}
		if signer != nil {
			sig, err := os.ReadFile(imageSig)
			if err != nil {
				return nil, err
			}
			if err := client.PushReferrer(ctx, repo, signatureReferrer(sig, index), index); err != nil {
				return nil, fmt.Errorf("image signature: %w", err)
			}
			fmt.Fprintf(stdout, "pushed signature %s@%s\n", o.Image.Repository, index.Digest)
			if err := signer.sigstoreImage(ctx, o.Image.Repository+"@"+index.Digest, stderr); err != nil {
				return nil, err
			}
		}
	}
	return &releaseResult{Project: p, Version: version, Assets: append(append(slices.Clone(shipped), filepath.Join(outDir, "SHA256SUMS")), signatures...)}, nil
}

// bundle writes the files under dir as a tar.gz whose entries start with
// the directory's name, such as deploy/compose.yaml.
func bundle(dir, path string, mtime time.Time) error {
	var files []release.File
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(filepath.Dir(dir), p)
		if err != nil {
			return err
		}
		files = append(files, release.File{Name: filepath.ToSlash(rel), Mode: 0o644, Data: b})
		return nil
	})
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := release.WriteTarGz(&buf, files, mtime); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}

// buildAll builds the targets in parallel, in the order of tenon.yaml.
func buildAll(ctx context.Context, p *project.Project, outDir string) ([]build.Result, error) {
	// Once, before the builds run in parallel: each would see the others'
	// files in a directory not yet marked as theirs.
	if err := build.Prepare(p, outDir); err != nil {
		return nil, err
	}
	targets := p.Build.Targets
	results := make([]build.Result, len(targets))
	errs := make([]error, len(targets))
	sem := make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/2))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i], errs[i] = build.Binary(ctx, p, t, outDir)
			if errs[i] != nil {
				errs[i] = fmt.Errorf("%s: %w", t, errs[i])
			}
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	for _, r := range results {
		if p.Build.MaxSize > 0 && r.Size > p.Build.MaxSize {
			return nil, fmt.Errorf("%s: %s > %s, the budget of build.max-size in tenon.yaml",
				r.Target, project.FormatSize(r.Size), project.FormatSize(p.Build.MaxSize))
		}
	}
	return results, nil
}

// buildImage makes the image of each platform from the linux binaries,
// on scratch or on the base image of tenon.yaml.
func buildImage(ctx context.Context, p *project.Project, bins []build.Result, version string, mtime time.Time) ([]oci.Image, oci.Blob, error) {
	im := p.Build.Outputs.Image
	spec := oci.Spec{Name: p.Name, Version: version, Revision: release.RevisionOf(bins[0].Path), Source: release.SourceOf(p.Module), Created: mtime}
	var baseRef oci.Ref
	var client *oci.Client
	if im.Base == "scratch" {
		ca, err := oci.CABundle(ctx, im.CACertificates)
		if err != nil {
			return nil, oci.Blob{}, err
		}
		spec.CABundle = ca
	} else {
		var err error
		if baseRef, err = oci.ParseRef(im.Base); err != nil {
			return nil, oci.Blob{}, err
		}
		client = oci.NewClient(baseRef.Registry)
	}
	var images []oci.Image
	for _, t := range im.Platforms {
		i := slices.IndexFunc(bins, func(r build.Result) bool { return r.Target == t })
		bin, err := os.ReadFile(bins[i].Path)
		if err != nil {
			return nil, oci.Blob{}, err
		}
		s := spec
		s.Binary = bin
		if client != nil {
			if s.Base, err = client.Pull(ctx, baseRef, t); err != nil {
				return nil, oci.Blob{}, fmt.Errorf("base image %s: %w", im.Base, err)
			}
		}
		img, err := oci.Build(s, t)
		if err != nil {
			return nil, oci.Blob{}, err
		}
		images = append(images, img)
	}
	return images, oci.Index(images), nil
}

// writeDockerfile writes dist/Dockerfile and, on scratch, dist/rootfs.
func writeDockerfile(ctx context.Context, p *project.Project, outDir string) error {
	im := p.Build.Outputs.Image
	if err := os.WriteFile(filepath.Join(outDir, "Dockerfile"), release.Dockerfile(p.Name, *im), 0o644); err != nil {
		return err
	}
	if im.Base != "scratch" {
		return nil
	}
	ca, err := oci.CABundle(ctx, im.CACertificates)
	if err != nil {
		return err
	}
	root := filepath.Join(outDir, "rootfs")
	for _, f := range oci.ScratchFiles(ca) {
		if f.Name == "data" {
			// Copied apart, with its owner: dist/data.
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(f.Name))
		if f.Mode.IsDir() {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			if err := os.Chmod(path, f.Mode.Perm()|f.Mode&fs.ModeSticky); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, f.Data, f.Mode.Perm()); err != nil {
			return err
		}
	}
	// /data is copied with --chown; docker copies a directory only with
	// something in it.
	if err := os.MkdirAll(filepath.Join(outDir, "data"), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "data", ".keep"), nil, 0o644)
}

// writePackages writes a package per format and linux target that the
// format has packages for, and returns their paths.
func writePackages(p *project.Project, bins []build.Result, version string, mtime time.Time, outDir string, stderr io.Writer) ([]string, error) {
	pk := p.Build.Outputs.Packages
	writers := map[string]func(io.Writer, pkg.Meta, []byte) error{"deb": pkg.Deb, "rpm": pkg.RPM, "apk": pkg.APK}
	var paths []string
	for _, b := range bins {
		if b.Target.OS != "linux" {
			continue
		}
		if _, ok := pkg.Arch("deb", b.Target); !ok {
			fmt.Fprintf(stderr, "tenon release: no packages for %s\n", b.Target)
			continue
		}
		bin, err := os.ReadFile(b.Path)
		if err != nil {
			return nil, err
		}
		m := pkg.Meta{Name: p.Name, Version: version, Target: b.Target, Maintainer: pk.Maintainer,
			Description: pk.Description, License: pk.License, Homepage: pk.Homepage, Service: pk.Service, Mtime: mtime}
		for _, format := range pk.Formats {
			v, err := pkg.Version(format, version)
			if err != nil && format == "apk" {
				fmt.Fprintf(stderr, "tenon release: no apk for %s: %v\n", b.Target, err)
				continue
			}
			if err != nil {
				return nil, err
			}
			arch, _ := pkg.Arch(format, b.Target)
			var buf bytes.Buffer
			if err := writers[format](&buf, m, bin); err != nil {
				return nil, fmt.Errorf("%s %s: %w", format, b.Target, err)
			}
			path := filepath.Join(outDir, pkg.FileName(format, m, v, arch))
			if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
				return nil, err
			}
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// writeManifests writes dist/installers and dist/deploy and returns the
// directories written.
func writeManifests(p *project.Project, bins []build.Result, archives []string, version, outDir string) ([]string, error) {
	o := p.Build.Outputs
	d := manifest.Data{Name: p.Name, Module: p.Module, Version: version, Description: p.Name, ReleaseURL: p.ReleaseURL}
	if pk := o.Packages; pk != nil {
		d.Description, d.License, d.Homepage, d.Maintainer = pk.Description, pk.License, pk.Homepage, pk.Maintainer
	}
	if o.Image != nil {
		d.Image = o.Image.Repository + ":" + version
	}
	for i, path := range archives {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		d.Assets = append(d.Assets, manifest.Asset{Target: bins[i].Target, Name: filepath.Base(path), SHA256: hex.EncodeToString(sum[:])})
	}
	if fi, err := os.Stat(filepath.Join(p.Dir, "migrations")); err == nil && fi.IsDir() {
		d.Migrations = true
	}
	if mod, err := os.ReadFile(filepath.Join(p.Dir, "go.mod")); err == nil {
		switch {
		case bytes.Contains(mod, []byte("github.com/smxgit/tenon/starters/pg")):
			d.Database = "postgres"
		case bytes.Contains(mod, []byte("github.com/smxgit/tenon/starters/mysql")):
			d.Database = "mysql"
		case bytes.Contains(mod, []byte("github.com/smxgit/tenon/starters/sqlite")):
			d.Database = "sqlite"
		}
	}
	var dirs []string
	for _, set := range []struct {
		dir   string
		kinds []string
		write func(manifest.Data, []string) (map[string][]byte, error)
	}{{"installers", o.Installers, manifest.Installers}, {"deploy", o.Deploy, manifest.Deploy}} {
		if len(set.kinds) == 0 {
			continue
		}
		files, err := set.write(d, set.kinds)
		if err != nil {
			return nil, err
		}
		for name, b := range files {
			path := filepath.Join(outDir, set.dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(path, b, 0o644); err != nil {
				return nil, err
			}
		}
		dirs = append(dirs, filepath.Join(outDir, set.dir))
	}
	return dirs, nil
}

// scanImage looks for secrets in what the release adds to the image: the
// binaries of its platforms. The base image is the user's choice, pinned
// by digest: it is not scanned.
func scanImage(p *project.Project, bins []build.Result, outDir string) error {
	for _, t := range p.Build.Outputs.Image.Platforms {
		i := slices.IndexFunc(bins, func(r build.Result) bool { return r.Target == t })
		b, err := os.ReadFile(bins[i].Path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(outDir, bins[i].Path)
		if fs := audit.ScanBinary(filepath.ToSlash(rel), b); len(fs) > 0 {
			return fmt.Errorf("image layer: %s %s: the image is not pushed; remove the secret from the code or its embedded files", fs[0].File, fs[0].Message)
		}
	}
	return nil
}

// writeVulnSummaries writes <name>_<ver>_<os>_<arch>.vulns for each
// binary: govulncheck's summary of an unstripped build of the same
// target, which tenon audit --binary re-audits as new vulnerabilities
// are published.
func writeVulnSummaries(ctx context.Context, p *project.Project, bins []build.Result, version, outDir string) ([]string, error) {
	tmp, err := os.MkdirTemp("", "tenon-vulns-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	var files []string
	for _, b := range bins {
		bin := filepath.Join(tmp, b.Target.Dir(), build.FileName(p.Name, b.Target))
		if err := build.Unstripped(ctx, p, b.Target, bin); err != nil {
			return nil, fmt.Errorf("%s: unstripped build: %w", b.Target, err)
		}
		var buf bytes.Buffer
		if err := audit.Extract(ctx, bin, &buf); err != nil {
			return nil, err
		}
		path := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s.vulns", p.Name, strings.TrimPrefix(version, "v"), b.Target.Dir()))
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			return nil, err
		}
		files = append(files, path)
	}
	return files, nil
}

// sbomReferrer is the referrer that attaches a CycloneDX SBOM to the
// image manifest it describes.
func sbomReferrer(cdx []byte, manifest oci.Blob) oci.Referrer {
	return oci.NewReferrer(sbom.CycloneDXType, sbom.CycloneDXType, cdx, manifest)
}

// signatureReferrer is the referrer that attaches the image signature to
// the image index.
func signatureReferrer(sig []byte, index oci.Blob) oci.Referrer {
	return oci.NewReferrer(sign.ArtifactType, sign.MediaType, sig, index)
}
