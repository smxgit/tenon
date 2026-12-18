package catalog

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ReadProject reads what Apply and Installed look at: the Go files of
// the main package pkg (relative to the module directory dir), its
// configuration file and its migrations README.
func ReadProject(dir, pkg string) (Project, error) {
	p := Project{}
	pkg = path.Clean(filepath.ToSlash(pkg))
	entries, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(pkg)))
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		if err := readInto(p, dir, path.Join(pkg, e.Name())); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{ConfigFile, "migrations/README.md"} {
		if err := readInto(p, dir, path.Join(pkg, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}
	if err := readInto(p, dir, GitIgnore); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return p, nil
}

// GitIgnore is the .gitignore of the module root, where Apply adds an
// entry's Ignore line.
const GitIgnore = ".gitignore"

func readInto(p Project, dir, name string) error {
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err == nil {
		p[name] = b
	}
	return err
}
