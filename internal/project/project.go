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

// Outputs is build.outputs: read by tenon release.
type Outputs struct {
	raw map[string]*yaml.Node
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
	top, err := mapping(root, "tenon.yaml", "name", "build")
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
	pr, ok := top["build"]
	if !ok {
		return nil
	}
	b, err := mapping(pr.Value, "build", "main", "max-size", "tags", "tzdata", "targets", "outputs")
	if err != nil {
		return err
	}
	for key, pr := range b {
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
			var o map[string]yaml.Pair
			o, err = mapping(pr.Value, "outputs", "archives", "image", "dockerfile", "packages", "installers", "deploy")
			if err == nil && len(o) > 0 {
				p.Build.Outputs.raw = map[string]*yaml.Node{}
				for k, v := range o {
					p.Build.Outputs.raw[k] = v.Value
				}
			}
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
