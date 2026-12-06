package main

import (
	"bytes"
	"context"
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

	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/oci"
	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/release"
	"github.com/smxgit/tenon/internal/yaml"
)

func releaseCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon release", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the module of the application")
	out := fs.String("out", "dist", "the output directory, relative to the module; emptied first")
	push := fs.Bool("push", false, "push the image to build.outputs.image.repository")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: tenon release [options]

Builds every target of tenon.yaml from a clean checkout and writes what
build.outputs asks for: archives and SHA256SUMS, the OCI image (a layout
in dist/image and a docker load archive per platform), a Dockerfile.
With --push, the image goes to its registry (credentials: OCI_USERNAME
and OCI_PASSWORD, or the docker configuration).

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
	p, err := project.Load(*dir)
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(p.Dir, project.FileName)); err != nil {
		return fmt.Errorf("tenon release reads the targets and outputs of %s: %w", project.FileName, err)
	}
	o := p.Build.Outputs
	for key, n := range map[string]*yaml.Node{"packages": o.Packages, "installers": o.Installers, "deploy": o.Deploy} {
		if n != nil {
			return fmt.Errorf("%s: build.outputs.%s arrives in a later v0.6 release", project.FileName, key)
		}
	}
	if *push && o.Image == nil {
		return errors.New("tenon release --push: tenon.yaml has no build.outputs.image")
	}
	outDir := *out
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(p.Dir, outDir)
	}
	if err := build.CheckOut(p, outDir); err != nil {
		return err
	}
	if o.Image != nil {
		ref, err := oci.ParseRef(o.Image.Repository)
		if err != nil {
			return fmt.Errorf("%s: build.outputs.image.repository: %w", project.FileName, err)
		}
		if ref.Tag != "" || ref.Digest != "" {
			return fmt.Errorf("%s: build.outputs.image.repository %q: leave the tag out, image.tags names them", project.FileName, o.Image.Repository)
		}
	}
	if !build.Owns(outDir) {
		return fmt.Errorf("%s was not written by tenon build: move its files, or choose another --out", outDir)
	}
	if err := os.RemoveAll(outDir); err != nil {
		return err
	}

	bins, err := buildAll(ctx, p, outDir)
	if err != nil {
		return err
	}
	version, err := release.VersionOf(bins[0].Path)
	if err != nil {
		return err
	}
	mtime := release.Epoch(p.Dir)
	var shipped, written []string
	if o.Archives != nil {
		files, err := release.Archives(p, bins, version, mtime, outDir)
		if err != nil {
			return err
		}
		shipped = append(shipped, files...)
	}
	var images []oci.Image
	var index oci.Blob
	if o.Image != nil {
		images, index, err = buildImage(ctx, p, bins, version, mtime)
		if err != nil {
			return err
		}
		if err := oci.WriteLayout(filepath.Join(outDir, "image"), index, images, version); err != nil {
			return err
		}
		written = append(written, filepath.Join(outDir, "image"))
		repoTag := o.Image.Repository + ":" + version
		for _, img := range images {
			var buf bytes.Buffer
			if err := oci.WriteDockerArchive(&buf, img, repoTag, mtime); err != nil {
				return err
			}
			path := filepath.Join(outDir, fmt.Sprintf("%s_%s_image_%s.tar", p.Name, strings.TrimPrefix(version, "v"), img.Platform.Dir()))
			if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
				return err
			}
			shipped = append(shipped, path)
		}
		if o.Dockerfile {
			if err := writeDockerfile(ctx, p, outDir); err != nil {
				return err
			}
			written = append(written, filepath.Join(outDir, "Dockerfile"))
		}
	}
	if err := release.WriteSums(outDir, shipped); err != nil {
		return err
	}
	written = append(written, filepath.Join(outDir, "SHA256SUMS"))
	for _, f := range append(shipped, written...) {
		rel, _ := filepath.Rel(p.Dir, f)
		if fi, err := os.Stat(f); err == nil && !fi.IsDir() {
			fmt.Fprintf(stdout, "%s  %s\n", rel, project.FormatSize(fi.Size()))
		} else {
			fmt.Fprintln(stdout, rel+string(filepath.Separator))
		}
	}
	if *push {
		ref, err := oci.ParseRef(o.Image.Repository)
		if err != nil {
			return err
		}
		var tags []string
		for _, t := range o.Image.Tags {
			tags = append(tags, strings.ReplaceAll(t, "{{version}}", version))
		}
		if err := oci.NewPushClient(ref.Registry).Push(ctx, ref, index, images, tags); err != nil {
			return err
		}
		for _, t := range tags {
			fmt.Fprintf(stdout, "pushed %s:%s\n", o.Image.Repository, t)
		}
	}
	return nil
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
