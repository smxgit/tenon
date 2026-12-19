// Package hello keeps, in testdata, what tenon new app hello --with templ
// writes, so that the Quick start page shows the real files.
package hello

import (
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/scaffold"
)

var update = flag.Bool("update", false, "rewrite the snapshot")

// skipped are the files whose content depends on versions.
var skipped = map[string]bool{"go.mod": true, "go.sum": true}

// generated reports whether path is written by templ generate, which
// the workflow runs over the whole module, testdata included.
func generated(path string) bool { return strings.HasSuffix(path, "_templ.go") }

func TestHelloSnapshot(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "hello")
	if _, err := scaffold.Write(scaffold.Options{Dir: dir, Module: "hello", TenonVersion: "v0.0.0", Templ: true}); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join("testdata", "hello")
	if *update {
		os.RemoveAll(want)
	}
	got := map[string]bool{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if skipped[rel] {
			return nil
		}
		got[rel] = true
		b, _ := os.ReadFile(path)
		dst := filepath.Join(want, rel)
		if *update {
			os.MkdirAll(filepath.Dir(dst), 0o755)
			return os.WriteFile(dst, b, 0o644)
		}
		if old, err := os.ReadFile(dst); err != nil || string(old) != string(b) {
			t.Errorf("%s differs from the scaffold: go test ./examples/hello -update", rel)
		}
		return nil
	})
	filepath.WalkDir(want, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if rel, _ := filepath.Rel(want, path); !got[rel] && !generated(rel) {
				t.Errorf("%s is no longer written by the scaffold", rel)
			}
		}
		return err
	})
}
