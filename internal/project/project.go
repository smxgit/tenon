// Package project reads an application's tenon.yaml: what tenon build and
// tenon release produce, and for which targets.
package project

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/smxgit/tenon/internal/yaml"
)

// FileName is the name of the project file, at the root of the module.
const FileName = "tenon.yaml"

// Project is an application module and its tenon.yaml.
type Project struct {
	// Dir is the module's directory, Module its path.
	Dir, Module string
	// Name names the binary and the release files: the last element of
	// the module path unless tenon.yaml says otherwise.
	Name  string
	Build Build
	// ReleaseURL is release.url: where the release files are downloaded,
	// with {{version}} for the tag. Installer manifests point there.
	ReleaseURL string
	// Audit is the audit section: what tenon audit blocks on.
	Audit Audit
	// Signing is release.signing: how releases are signed.
	Signing Signing
}

// Signing is the release.signing section of tenon.yaml.
type Signing struct {
	// PublicKey is the keyring the release must be signed for, relative
	// to the module; "" when releases are not signed.
	PublicKey string
	// Sigstore also signs with cosign.
	Sigstore bool
}

// Audit is the audit section of tenon.yaml.
type Audit struct {
	// FailOn is audit.vulns.fail-on: reachable (the default) blocks on
	// vulnerabilities the application's code reaches, any on every one,
	// never on none.
	FailOn string
	// VulnDB is audit.vulns.db, the vulnerability database govulncheck
	// reads; empty for its default.
	VulnDB string
	// Deny is audit.licenses.deny: SPDX identifiers that block.
	Deny []string
	// Ignore is audit.secrets.ignore: slash path globs the secret scan
	// skips; "**" matches any number of directories.
	Ignore []string
}

// Build is the build section of tenon.yaml.
type Build struct {
	// Main is the package to build, relative to the module.
	Main string
	// MaxSize is the size budget of a binary in bytes, 0 for none.
	MaxSize int64
	// Tags are added to the build tags.
	Tags []string
	// TZData embeds the time zone database (build tag timetzdata).
	TZData bool
	// Targets are the platforms tenon release builds for.
	Targets []Target
	// Outputs says what tenon release makes of the binaries.
	Outputs Outputs
}

// Outputs is build.outputs: what tenon release makes of the binaries.
// A nil section is not produced.
type Outputs struct {
	Archives *Archives
	Image    *Image
	// Dockerfile writes a Dockerfile that uses the built binaries.
	Dockerfile bool
	// Packages are deb, rpm and apk packages of the linux binaries.
	Packages *Packages
	// Installers are manifests of homebrew, scoop and winget.
	Installers []string
	// Deploy are deployment manifests: kustomize, helm, compose,
	// systemd, launchd.
	Deploy []string
}

// Packages is build.outputs.packages.
type Packages struct {
	// Formats are deb, rpm and apk by default.
	Formats []string
	// Service installs a systemd unit (an OpenRC script in the apk).
	Service bool
	// Maintainer, such as "Acme <ops@acme.example>", is required.
	Maintainer string
	// Description defaults to the project name.
	Description, License, Homepage string
}

// Archives is build.outputs.archives.
type Archives struct {
	// Formats are tar.gz and zip: with both, Windows gets zip and the
	// other systems tar.gz.
	Formats []string
}

// Image is build.outputs.image: an OCI image of the linux binaries.
type Image struct {
	// Repository is where the image is pushed, such as ghcr.io/acme/shop.
	Repository string
	// Base is scratch, or an image the binary is added to.
	Base string
	// CACertificates is the CA bundle of a scratch image: empty for the
	// Mozilla bundle Tenon pins, a file, or none.
	CACertificates string
	// Platforms are the linux targets in the image.
	Platforms []Target
	// Tags are pushed; {{version}} is the release version.
	Tags []string
}

// Target is a platform: GOOS, GOARCH and an optional variant (GOARM,
// GOAMD64 or GOARM64 level).
type Target struct{ OS, Arch, Variant string }

// String writes os/arch[/variant].
func (t Target) String() string {
	if t.Variant == "" {
		return t.OS + "/" + t.Arch
	}
	return t.OS + "/" + t.Arch + "/" + t.Variant
}

// Dir is the target as a file name: os_arch[_variant].
func (t Target) Dir() string { return strings.ReplaceAll(t.String(), "/", "_") }

// ParseTarget reads os/arch[/variant].
func ParseTarget(s string) (Target, error) {
	parts := strings.Split(s, "/")
	bad := func(why string) (Target, error) { return Target{}, fmt.Errorf("target %q: %s", s, why) }
	if len(parts) < 2 || len(parts) > 3 || parts[0] == "" || parts[1] == "" {
		return bad("want os/arch or os/arch/variant, such as linux/arm64 or linux/arm/v7")
	}
	t := Target{OS: parts[0], Arch: parts[1]}
	if len(parts) == 3 {
		t.Variant = parts[2]
		var ok bool
		switch t.Arch {
		case "arm":
			ok = slices.Contains([]string{"v5", "v6", "v7"}, t.Variant)
		case "amd64":
			ok = slices.Contains([]string{"v1", "v2", "v3", "v4"}, t.Variant)
		case "arm64":
			ok = strings.HasPrefix(t.Variant, "v8.") || strings.HasPrefix(t.Variant, "v9.")
		}
		if !ok {
			return bad("unknown variant " + t.Variant + " for " + t.Arch)
		}
	}
	return t, nil
}

// Load reads the module in dir and its tenon.yaml, if there is one.
func Load(dir string) (*Project, error) {
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return nil, fmt.Errorf("%s is not a Go module: %w", dir, err)
	}
	p := &Project{Dir: dir, Module: modulePath(mod)}
	if p.Module == "" {
		return nil, fmt.Errorf("%s: no module line in go.mod", dir)
	}
	p.Name = defaultName(p.Module)
	p.Audit.FailOn = "reachable"
	p.Build = Build{Main: ".", TZData: true, Targets: []Target{{OS: runtime.GOOS, Arch: runtime.GOARCH}}}
	src, err := os.ReadFile(filepath.Join(dir, FileName))
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	root, err := yaml.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", FileName, err)
	}
	if err := p.read(root); err != nil {
		return nil, err
	}
	return p, nil
}

func modulePath(mod []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(mod))
	for sc.Scan() {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "module"); ok {
			return strings.Trim(strings.TrimSpace(rest), `"`)
		}
	}
	return ""
}

// defaultName is the last element of a module path, skipping a major
// version suffix: example.com/shop/v2 is shop.
func defaultName(module string) string {
	name := path.Base(module)
	if len(name) > 1 && name[0] == 'v' && strings.Trim(name[1:], "0123456789") == "" && module != name {
		name = path.Base(path.Dir(module))
	}
	return name
}

// errAt is an error at a line of tenon.yaml.
func errAt(line int, format string, args ...any) error {
	return fmt.Errorf("%s:%d: %s", FileName, line, fmt.Sprintf(format, args...))
}

// mapping checks that n is a mapping with known keys and returns its
// pairs by key.
func mapping(n *yaml.Node, what string, known ...string) (map[string]yaml.Pair, error) {
	if n.Kind == yaml.Null {
		return nil, nil
	}
	if n.Kind != yaml.Mapping {
		return nil, errAt(n.Line, "%s: want a mapping", what)
	}
	m := map[string]yaml.Pair{}
	for _, pr := range n.Pairs {
		if pr.Key == "sign" {
			return nil, errAt(pr.Line, "sign: signing arrives in v0.7 (tenon audit, SBOM, signatures)")
		}
		if !slices.Contains(known, pr.Key) {
			return nil, errAt(pr.Line, "unknown key %q", pr.Key)
		}
		m[pr.Key] = pr
	}
	return m, nil
}

func scalar(pr yaml.Pair) (string, error) {
	if pr.Value.Kind != yaml.Scalar {
		return "", errAt(pr.Line, "%s: want a single value", pr.Key)
	}
	return pr.Value.Value, nil
}

func list(pr yaml.Pair) ([]string, error) {
	if pr.Value.Kind != yaml.Sequence {
		return nil, errAt(pr.Line, "%s: want a list, such as [a, b]", pr.Key)
	}
	var out []string
	for _, it := range pr.Value.Items {
		if it.Kind != yaml.Scalar {
			return nil, errAt(it.Line, "%s: want a list of values", pr.Key)
		}
		out = append(out, it.Value)
	}
	return out, nil
}

func (p *Project) read(root *yaml.Node) error {
	top, err := mapping(root, "tenon.yaml", "name", "release", "audit", "build")
	if err != nil {
		return err
	}
	if pr, ok := top["name"]; ok {
		if p.Name, err = scalar(pr); err != nil {
			return err
		}
		if !validName(p.Name) {
			return errAt(pr.Line, "name %q: want letters, digits, '.', '_' or '-', starting with a letter or digit: it names files", p.Name)
		}
	}
	if pr, ok := top["release"]; ok {
		r, err := mapping(pr.Value, "release", "url", "signing")
		if err != nil {
			return err
		}
		if pr, ok := r["signing"]; ok {
			if err := p.readSigning(pr); err != nil {
				return err
			}
		}
		if pr, ok := r["url"]; ok {
			if p.ReleaseURL, err = scalar(pr); err != nil {
				return err
			}
		}
	}
	if pr, ok := top["audit"]; ok {
		if err := p.readAudit(pr); err != nil {
			return err
		}
	}
	pr, ok := top["build"]
	if !ok {
		return nil
	}
	// outputs comes last: image platforms default to the targets.
	keys := []string{"main", "max-size", "tags", "tzdata", "targets", "outputs"}
	b, err := mapping(pr.Value, "build", keys...)
	if err != nil {
		return err
	}
	for _, key := range keys {
		pr, ok := b[key]
		if !ok {
			continue
		}
		switch key {
		case "main":
			if p.Build.Main, err = scalar(pr); err == nil {
				p.Build.Main = relativeMain(p.Build.Main)
			}
		case "max-size":
			var s string
			if s, err = scalar(pr); err == nil {
				if p.Build.MaxSize, err = ParseSize(s); err != nil {
					err = errAt(pr.Line, "max-size: %v", err)
				}
			}
		case "tags":
			p.Build.Tags, err = list(pr)
		case "tzdata":
			var s string
			if s, err = scalar(pr); err == nil {
				switch s {
				case "true":
					p.Build.TZData = true
				case "false":
					p.Build.TZData = false
				default:
					err = errAt(pr.Line, "tzdata: want true or false, not %q", s)
				}
			}
		case "targets":
			var ts []string
			if ts, err = list(pr); err == nil {
				p.Build.Targets = nil
				for _, s := range ts {
					t, terr := ParseTarget(s)
					if terr != nil {
						return errAt(pr.Line, "%v", terr)
					}
					p.Build.Targets = append(p.Build.Targets, t)
				}
			}
		case "outputs":
			err = p.readOutputs(pr.Value)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// validName reports whether a project name can name files: the binary,
// archives, packages.
func validName(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for i, c := range []byte(s) {
		alnum := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
		if !alnum && (i == 0 || c != '.' && c != '_' && c != '-') {
			return false
		}
	}
	return true
}

// relativeMain makes build.main a path: go reads cmd/srv as a package of
// the standard library, ./cmd/srv as a directory of the module.
func relativeMain(s string) string {
	if s == "." || s == ".." || strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") || strings.HasPrefix(s, "/") {
		return s
	}
	return "./" + s
}

func (p *Project) readOutputs(n *yaml.Node) error {
	o, err := mapping(n, "outputs", "archives", "image", "dockerfile", "packages", "installers", "deploy")
	if err != nil {
		return err
	}
	out := &p.Build.Outputs
	if pr, ok := o["archives"]; ok {
		out.Archives = &Archives{Formats: []string{"tar.gz", "zip"}}
		a, err := mapping(pr.Value, "archives", "formats")
		if err != nil {
			return err
		}
		if pr, ok := a["formats"]; ok {
			if out.Archives.Formats, err = list(pr); err != nil {
				return err
			}
			if len(out.Archives.Formats) == 0 {
				return errAt(pr.Line, "formats: want tar.gz, zip or both")
			}
			for i, f := range out.Archives.Formats {
				if f != "tar.gz" && f != "zip" {
					return errAt(pr.Line, "formats: %q: want tar.gz or zip", f)
				}
				if slices.Contains(out.Archives.Formats[:i], f) {
					return errAt(pr.Line, "formats: %s is listed twice", f)
				}
			}
		}
	}
	if pr, ok := o["image"]; ok {
		if out.Image, err = p.readImage(pr); err != nil {
			return err
		}
	}
	if pr, ok := o["dockerfile"]; ok {
		s, err := scalar(pr)
		if err != nil {
			return err
		}
		if s != "true" && s != "false" {
			return errAt(pr.Line, "dockerfile: want true or false, not %q", s)
		}
		out.Dockerfile = s == "true"
		if out.Dockerfile && out.Image == nil {
			return errAt(pr.Line, "dockerfile: it builds the image: add build.outputs.image")
		}
	}
	if pr, ok := o["packages"]; ok {
		if out.Packages, err = p.readPackages(pr); err != nil {
			return err
		}
	}
	if pr, ok := o["installers"]; ok {
		if out.Installers, err = names(pr, "homebrew", "scoop", "winget"); err != nil {
			return err
		}
		for _, k := range out.Installers {
			if err := p.archiveFor(k); err != nil {
				return errAt(pr.Line, "%v", err)
			}
		}
	}
	if pr, ok := o["deploy"]; ok {
		if out.Deploy, err = names(pr, "kustomize", "helm", "compose", "systemd", "launchd"); err != nil {
			return err
		}
		for _, k := range out.Deploy {
			if out.Image == nil && (k == "kustomize" || k == "helm" || k == "compose") {
				return errAt(pr.Line, "deploy: %s needs build.outputs.image", k)
			}
		}
	}
	return nil
}

// names reads a list of distinct values among known.
func names(pr yaml.Pair, known ...string) ([]string, error) {
	l, err := list(pr)
	if err != nil {
		return nil, err
	}
	for i, s := range l {
		if !slices.Contains(known, s) {
			return nil, errAt(pr.Line, "%s: %q: want %s", pr.Key, s, strings.Join(known, ", "))
		}
		if slices.Contains(l[:i], s) {
			return nil, errAt(pr.Line, "%s: %s is listed twice", pr.Key, s)
		}
	}
	return l, nil
}

// archiveFor checks that an installer finds its archives: tar.gz of a
// darwin or linux target for homebrew, zip of a windows target for scoop
// and winget.
func (p *Project) archiveFor(kind string) error {
	a := p.Build.Outputs.Archives
	want := "tar.gz"
	oses := []string{"darwin", "linux"}
	if kind != "homebrew" {
		want, oses = "zip", []string{"windows"}
	}
	if a != nil {
		for _, t := range p.Build.Targets {
			if slices.Contains(oses, t.OS) && ArchiveFormat(a.Formats, t) == want {
				return nil
			}
		}
	}
	return fmt.Errorf("installers: %s needs build.outputs.archives with a %s archive of a %s target", kind, want, strings.Join(oses, " or "))
}

// ArchiveFormat is the format of a target's archive: with both formats,
// zip for windows and tar.gz for the others.
func ArchiveFormat(formats []string, t Target) string {
	if len(formats) == 1 {
		return formats[0]
	}
	if t.OS == "windows" {
		return "zip"
	}
	return "tar.gz"
}

func (p *Project) readPackages(pr yaml.Pair) (*Packages, error) {
	m, err := mapping(pr.Value, "packages", "formats", "service", "maintainer", "description", "license", "homepage")
	if err != nil {
		return nil, err
	}
	pk := &Packages{Formats: []string{"deb", "rpm", "apk"}, Service: true, Description: p.Name}
	if f, ok := m["formats"]; ok {
		if pk.Formats, err = names(f, "deb", "rpm", "apk"); err != nil {
			return nil, err
		}
		if len(pk.Formats) == 0 {
			return nil, errAt(f.Line, "formats: want deb, rpm, apk or some of them")
		}
	}
	if s, ok := m["service"]; ok {
		v, err := scalar(s)
		if err != nil {
			return nil, err
		}
		if v != "true" && v != "false" {
			return nil, errAt(s.Line, "service: want true or false, not %q", v)
		}
		pk.Service = v == "true"
	}
	for key, dst := range map[string]*string{"maintainer": &pk.Maintainer, "description": &pk.Description, "license": &pk.License, "homepage": &pk.Homepage} {
		if s, ok := m[key]; ok {
			if *dst, err = scalar(s); err != nil {
				return nil, err
			}
		}
	}
	if pk.Maintainer == "" {
		return nil, errAt(pr.Line, `packages: maintainer is required, such as "Acme <ops@acme.example>"`)
	}
	return pk, nil
}

func (p *Project) readImage(pr yaml.Pair) (*Image, error) {
	m, err := mapping(pr.Value, "image", "repository", "base", "ca-certificates", "platforms", "tags")
	if err != nil {
		return nil, err
	}
	im := &Image{Base: "scratch", Tags: []string{"{{version}}", "latest"}}
	for key, dst := range map[string]*string{"repository": &im.Repository, "base": &im.Base, "ca-certificates": &im.CACertificates} {
		if pr, ok := m[key]; ok {
			if *dst, err = scalar(pr); err != nil {
				return nil, err
			}
		}
	}
	if im.Base != "scratch" && !strings.Contains(im.Base, "@sha256:") {
		return nil, errAt(pr.Line, "image: base %q: pin it by digest, such as %s@sha256:<digest>, so that releases stay reproducible", im.Base, im.Base)
	}
	if c := im.CACertificates; c != "" && c != "none" && !filepath.IsAbs(c) {
		im.CACertificates = filepath.Join(p.Dir, c)
	}
	if im.Repository == "" {
		return nil, errAt(pr.Line, "image: repository is required, such as ghcr.io/acme/%s", p.Name)
	}
	if pr, ok := m["tags"]; ok {
		if im.Tags, err = list(pr); err != nil {
			return nil, err
		}
	}
	pr2, ok := m["platforms"]
	if !ok {
		for _, t := range p.Build.Targets {
			if t.OS == "linux" {
				im.Platforms = append(im.Platforms, t)
			}
		}
		if len(im.Platforms) == 0 {
			return nil, errAt(pr.Line, "image: build.targets has no linux target")
		}
		return im, nil
	}
	names, err := list(pr2)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errAt(pr2.Line, "platforms: list at least one linux target, or leave it out")
	}
	for _, s := range names {
		t, err := ParseTarget(s)
		if err != nil {
			return nil, errAt(pr2.Line, "%v", err)
		}
		if t.OS != "linux" {
			return nil, errAt(pr2.Line, "platforms: %s: images hold linux binaries", s)
		}
		if !slices.Contains(p.Build.Targets, t) {
			return nil, errAt(pr2.Line, "platforms: %s is not in build.targets", s)
		}
		im.Platforms = append(im.Platforms, t)
	}
	return im, nil
}

func (p *Project) readSigning(pr yaml.Pair) error {
	s, err := mapping(pr.Value, "release.signing", "public-key", "sigstore")
	if err != nil {
		return err
	}
	if pr, ok := s["public-key"]; ok {
		if p.Signing.PublicKey, err = scalar(pr); err != nil {
			return err
		}
	}
	if pr, ok := s["sigstore"]; ok {
		v, err := scalar(pr)
		if err != nil {
			return err
		}
		if v != "true" && v != "false" {
			return errAt(pr.Line, "release.signing.sigstore: want true or false, not %q", v)
		}
		p.Signing.Sigstore = v == "true"
	}
	if p.Signing.PublicKey == "" {
		return errAt(pr.Line, "release.signing: public-key names the keyring releases are signed for, such as tenon.pub")
	}
	return nil
}

func (p *Project) readAudit(pr yaml.Pair) error {
	a, err := mapping(pr.Value, "audit", "vulns", "licenses", "secrets")
	if err != nil {
		return err
	}
	if pr, ok := a["vulns"]; ok {
		v, err := mapping(pr.Value, "audit.vulns", "fail-on", "db")
		if err != nil {
			return err
		}
		if pr, ok := v["fail-on"]; ok {
			if p.Audit.FailOn, err = scalar(pr); err != nil {
				return err
			}
			if !slices.Contains([]string{"reachable", "any", "never"}, p.Audit.FailOn) {
				return errAt(pr.Line, "audit.vulns.fail-on %q: want reachable, any or never", p.Audit.FailOn)
			}
		}
		if pr, ok := v["db"]; ok {
			if p.Audit.VulnDB, err = scalar(pr); err != nil {
				return err
			}
		}
	}
	if pr, ok := a["licenses"]; ok {
		l, err := mapping(pr.Value, "audit.licenses", "deny")
		if err != nil {
			return err
		}
		if pr, ok := l["deny"]; ok {
			if p.Audit.Deny, err = list(pr); err != nil {
				return err
			}
		}
	}
	if pr, ok := a["secrets"]; ok {
		sec, err := mapping(pr.Value, "audit.secrets", "ignore")
		if err != nil {
			return err
		}
		if pr, ok := sec["ignore"]; ok {
			if p.Audit.Ignore, err = list(pr); err != nil {
				return err
			}
		}
	}
	return nil
}
