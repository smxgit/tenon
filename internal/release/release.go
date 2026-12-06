package release

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/project"
)

// Epoch is the one time written into release files: SOURCE_DATE_EPOCH
// when set, else the time of the commit in dir, else the Unix epoch.
func Epoch(dir string) time.Time {
	if s := os.Getenv("SOURCE_DATE_EPOCH"); s != "" {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return time.Unix(n, 0).UTC()
		}
	}
	cmd := exec.Command("git", "log", "-1", "--format=%ct")
	cmd.Dir = dir
	if out, err := cmd.Output(); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64); err == nil {
			return time.Unix(n, 0).UTC()
		}
	}
	return time.Unix(0, 0).UTC()
}

// VersionOf is the module version the go command wrote into a binary. A
// release is built from a commit as it is: a version with +dirty, or none,
// is an error.
func VersionOf(binary string) (string, error) {
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		return "", err
	}
	v := info.Main.Version
	if v == "" || v == "(devel)" || strings.Contains(v, "+dirty") {
		if v == "" {
			v = "(devel)"
		}
		return "", fmt.Errorf("tenon release needs a clean checkout of a tag or commit (version %s)", v)
	}
	return v, nil
}

// RevisionOf is the commit a binary was built from, as the go command
// wrote it, or "".
func RevisionOf(binary string) string {
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		return ""
	}
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}

// Archives writes an archive per binary into outDir, with the README and
// LICENSE files of the module, and returns their paths in the order of
// bins. version is written without its leading v.
func Archives(p *project.Project, bins []build.Result, version string, mtime time.Time, outDir string) ([]string, error) {
	var extra []File
	entries, err := os.ReadDir(p.Dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		up := strings.ToUpper(e.Name())
		if e.Type().IsRegular() && (strings.HasPrefix(up, "README") || strings.HasPrefix(up, "LICENSE")) {
			b, err := os.ReadFile(filepath.Join(p.Dir, e.Name()))
			if err != nil {
				return nil, err
			}
			extra = append(extra, File{Name: e.Name(), Mode: 0o644, Data: b})
		}
	}
	formats := p.Build.Outputs.Archives.Formats
	version = strings.TrimPrefix(version, "v")
	var paths []string
	for _, r := range bins {
		format := formats[0]
		if len(formats) > 1 {
			format = "tar.gz"
			if r.Target.OS == "windows" {
				format = "zip"
			}
		}
		bin, err := os.ReadFile(r.Path)
		if err != nil {
			return nil, err
		}
		files := append(slices.Clone(extra), File{Name: build.FileName(p.Name, r.Target), Mode: 0o755, Data: bin})
		var buf bytes.Buffer
		if format == "zip" {
			err = WriteZip(&buf, files, mtime)
		} else {
			err = WriteTarGz(&buf, files, mtime)
		}
		if err != nil {
			return nil, err
		}
		path := filepath.Join(outDir, fmt.Sprintf("%s_%s_%s.%s", p.Name, version, r.Target.Dir(), format))
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// WriteSums writes outDir/SHA256SUMS: a line "<hex>  <name>" per file,
// sorted by name, as sha256sum -c reads them.
func WriteSums(outDir string, files []string) error {
	var lines []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		lines = append(lines, hex.EncodeToString(sum[:])+"  "+filepath.Base(f)+"\n")
	}
	slices.SortFunc(lines, func(a, b string) int { return strings.Compare(a[66:], b[66:]) })
	return os.WriteFile(filepath.Join(outDir, "SHA256SUMS"), []byte(strings.Join(lines, "")), 0o644)
}

// SourceOf is the repository URL of a module whose path starts with a
// host, as OCI labels and registries link it: https://<path>, without a
// major version suffix.
func SourceOf(module string) string {
	host, _, ok := strings.Cut(module, "/")
	if !ok || !strings.Contains(host, ".") {
		return ""
	}
	if i := strings.LastIndexByte(module, '/'); i > 0 {
		if last := module[i+1:]; len(last) > 1 && last[0] == 'v' && strings.Trim(last[1:], "0123456789") == "" {
			module = module[:i]
		}
	}
	return "https://" + module
}
