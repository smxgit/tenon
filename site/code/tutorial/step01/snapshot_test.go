package main

import (
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/scaffold"
)

var update = flag.Bool("update", false, "rewrite step 1 from the scaffold")

// own are the files of this directory that the scaffold does not write.
func own(rel string) bool {
	return rel == "snapshot_test.go" || strings.HasSuffix(rel, "_templ.go")
}

// Step 1 is exactly what tenon new app bookshelf --with templ writes,
// go.mod and go.sum aside (this directory is a package of site/code).
func TestStep01IsTheScaffold(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "bookshelf")
	if _, err := scaffold.Write(scaffold.Options{Dir: dir, Module: "bookshelf", TenonVersion: "v0.0.0", Templ: true}); err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		if rel == "go.mod" || rel == "go.sum" {
			return nil
		}
		got[rel] = true
		b, _ := os.ReadFile(path)
		if *update {
			os.MkdirAll(filepath.Dir(rel), 0o755)
			return os.WriteFile(rel, b, 0o644)
		}
		if old, err := os.ReadFile(rel); err != nil || string(old) != string(b) {
			t.Errorf("%s differs from the scaffold: go test ./tutorial/step01 -update", rel)
		}
		return nil
	})
	filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !got[path] && !own(path) {
			t.Errorf("%s is not written by the scaffold", path)
		}
		return err
	})
}
