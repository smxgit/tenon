package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/ci"
	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/release"
	"github.com/smxgit/tenon/internal/sbom"
)

// sbomSet is what writeSBOMs wrote.
type sbomSet struct {
	// Files are the SBOM files, two per target.
	Files []string
	// CycloneDX is the CycloneDX document of each target, by os/arch.
	CycloneDX map[string][]byte
	// GoVersion is the toolchain the binaries were built with.
	GoVersion string
}

// writeSBOMs writes the CycloneDX and SPDX SBOMs of each binary into
// outDir. archives are the archives' paths in the order of bins, or nil.
func writeSBOMs(ctx context.Context, p *project.Project, bins []build.Result, archives []string, mtime time.Time, outDir string) (*sbomSet, error) {
	set := &sbomSet{CycloneDX: map[string][]byte{}}
	for i, bin := range bins {
		archive := ""
		if i < len(archives) {
			archive = filepath.Base(archives[i])
		}
		d, err := sbom.Read(ctx, bin, p, archive, mtime)
		if err != nil {
			return nil, fmt.Errorf("SBOM of %s: %w", bin.Target, err)
		}
		d.Tool = version()
		set.GoVersion = "go" + d.Go.Version
		base := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s", p.Name, d.Version, bin.Target.Dir()))
		var cdx, spdx bytes.Buffer
		if err := sbom.CycloneDX(&cdx, d); err != nil {
			return nil, err
		}
		if err := sbom.SPDX(&spdx, d, sbom.Namespace(release.SourceOf(p.Module), d)); err != nil {
			return nil, err
		}
		for path, b := range map[string][]byte{base + ".cdx.json": cdx.Bytes(), base + ".spdx.json": spdx.Bytes()} {
			if err := os.WriteFile(path, b, 0o644); err != nil {
				return nil, err
			}
		}
		set.Files = append(set.Files, base+".cdx.json", base+".spdx.json")
		set.CycloneDX[bin.Target.String()] = cdx.Bytes()
	}
	return set, nil
}

// writeProvenance writes <name>_<version>.intoto.json for the release of
// tag, whose subjects are the shipped files, and returns its path.
func writeProvenance(p *project.Project, bins []build.Result, shipped []string, tag, goVersion string, env ci.Env, outDir string) (string, error) {
	cfg, err := os.ReadFile(filepath.Join(p.Dir, project.FileName))
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(cfg)
	b := sbom.Build{
		Tag: tag, Commit: release.RevisionOf(bins[0].Path), Repository: release.SourceOf(p.Module),
		ConfigSHA256: hex.EncodeToString(sum[:]), Platform: env.Platform, RunURL: env.RunURL,
		GoVersion: goVersion, TenonVersion: version(),
	}
	if env.ServerURL != "" && env.Repository != "" {
		b.Repository = strings.TrimSuffix(env.ServerURL, "/") + "/" + env.Repository
	}
	if b.Commit == "" {
		b.Commit = env.Commit
	}
	var buf bytes.Buffer
	if err := sbom.Provenance(&buf, shipped, b); err != nil {
		return "", err
	}
	path := filepath.Join(outDir, fmt.Sprintf("%s_%s.intoto.json", p.Name, strings.TrimPrefix(tag, "v")))
	return path, os.WriteFile(path, buf.Bytes(), 0o644)
}
