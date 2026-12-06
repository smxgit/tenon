// Package sbom describes what a release binary is made of: the SBOM of
// each target, in CycloneDX and SPDX, and the provenance of the release.
package sbom

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/audit"
	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/project"
)

const tenonModule = "github.com/smxgit/tenon"

// Component is a part of the binary: the application itself, the Go
// standard library, a Go module or an embedded asset.
type Component struct {
	// Kind is application, go, library or asset.
	Kind          string
	Name, Version string
	// PURL is the package URL: pkg:golang/<path>@<version>,
	// pkg:golang/stdlib@<go version>, pkg:npm/<name>@<version>.
	PURL string
	// H1 is the go.sum hash of a module, "" when there is none.
	H1 string
	// SHA256 is the hex digest of the binary, for the application, or of
	// the file, for an asset.
	SHA256 string
	// Licenses are SPDX identifiers, alternatives when there are several.
	Licenses []string
}

// Document is the SBOM of one target, in neither format.
type Document struct {
	// Name is the project's name, Version the binary's without its v.
	Name, Version string
	Target        project.Target
	// Archive is the name of the archive that carries the binary, "" when
	// none does.
	Archive string
	// Tool is the version of Tenon that writes the document.
	Tool string
	Main Component
	Go   Component
	// Deps are the Go modules and assets, sorted by PURL.
	Deps []Component
	// Settings are the build settings, in the binary's order.
	Settings [][2]string
	Created  time.Time
}

// Read describes the binary bin of the project p from the information
// the go command wrote into it, the licences of the modules it links and
// the assets their assets.lock lists.
func Read(ctx context.Context, bin build.Result, p *project.Project, archive string, created time.Time) (*Document, error) {
	info, err := buildinfo.ReadFile(bin.Path)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(bin.Path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(b)
	version := info.Main.Version
	if version == "(devel)" {
		version = ""
	}
	goVersion, _, _ := strings.Cut(strings.TrimPrefix(info.GoVersion, "go"), " ")
	d := &Document{
		Name: p.Name, Version: strings.TrimPrefix(version, "v"), Target: bin.Target, Archive: archive, Created: created,
		Main: Component{Kind: "application", Name: info.Main.Path, Version: version, PURL: goPURL(info.Main.Path, version),
			SHA256: hex.EncodeToString(sum[:]), Licenses: audit.ModuleLicenses(p.Dir)},
		Go: Component{Kind: "go", Name: "stdlib", Version: goVersion, PURL: goPURL("stdlib", goVersion)},
	}
	for _, s := range info.Settings {
		d.Settings = append(d.Settings, [2]string{s.Key, s.Value})
	}
	var paths []string
	linksTenon := false
	for _, m := range info.Deps {
		paths = append(paths, m.Path)
		linksTenon = linksTenon || m.Path == tenonModule
	}
	dirs, err := moduleDirs(ctx, p.Dir, paths)
	if err != nil {
		return nil, err
	}
	for _, m := range info.Deps {
		c := Component{Kind: "library", Name: m.Path, Version: m.Version, H1: m.Sum}
		if r := m.Replace; r != nil {
			// A module replaced by another keeps the replacement's version
			// and sum; one replaced by a local directory, written with the
			// version (devel), has neither.
			c.Version, c.H1 = "", ""
			if r.Version != "" && r.Version != "(devel)" {
				c.Name, c.Version, c.H1 = r.Path, r.Version, r.Sum
			}
		}
		c.PURL = goPURL(c.Name, c.Version)
		if dir := dirs[m.Path]; dir != "" {
			c.Licenses = audit.ModuleLicenses(dir)
		}
		d.Deps = append(d.Deps, c)
	}
	assets, err := audit.LockedAssets(ctx, p.Dir)
	if err != nil {
		return nil, err
	}
	for _, a := range assets {
		if strings.HasPrefix(a.File, tenonModule+"/") && !linksTenon {
			continue
		}
		c := Component{Kind: "asset", Name: a.Name, Version: a.Version, PURL: assetPURL(a), SHA256: a.SHA256}
		if a.License != "" {
			c.Licenses = []string{a.License}
		}
		d.Deps = append(d.Deps, c)
	}
	slices.SortFunc(d.Deps, func(a, b Component) int { return strings.Compare(a.PURL, b.PURL) })
	return d, nil
}

// moduleDirs returns the directory of each module path, as the go command
// in dir finds it: "" for one not downloaded.
func moduleDirs(ctx context.Context, dir string, paths []string) (map[string]string, error) {
	dirs := map[string]string{}
	if len(paths) == 0 {
		return dirs, nil
	}
	cmd := exec.CommandContext(ctx, "go", append([]string{"list", "-m", "-e", "-json"}, paths...)...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -m: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	dec := jsontext.NewDecoder(bytes.NewReader(out))
	for {
		var m struct {
			Path, Dir string
			Replace   *struct{ Dir string }
		}
		if err := json.UnmarshalDecode(dec, &m); errors.Is(err, io.EOF) {
			return dirs, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list -m: %w", err)
		}
		d := m.Dir
		if m.Replace != nil && m.Replace.Dir != "" {
			d = m.Replace.Dir
			if !filepath.IsAbs(d) {
				d = filepath.Join(dir, d)
			}
		}
		dirs[m.Path] = d
	}
}

// purlVersion escapes a version for a package URL: + is %2B.
func purlVersion(v string) string {
	if v == "" {
		return ""
	}
	return "@" + strings.ReplaceAll(v, "+", "%2B")
}

func goPURL(path, version string) string { return "pkg:golang/" + path + purlVersion(version) }

func assetPURL(a audit.Asset) string {
	name := a.Name
	if rest, ok := strings.CutPrefix(name, "@"); ok {
		name = "%40" + rest // an npm scope
	}
	return "pkg:" + cmp.Or(a.Ecosystem, "generic") + "/" + name + purlVersion(a.Version)
}
