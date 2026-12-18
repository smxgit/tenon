package sbom

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/project"
)

var epoch = time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

// buildApp writes a module with files, builds it for the host and
// returns its project and binary.
func buildApp(t *testing.T, files map[string]string) (*project.Project, build.Result) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds a binary")
	}
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "app")
	cmd := exec.Command("go", "build", "-trimpath", "-o", bin, ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p, build.Result{Target: project.Target{OS: "linux", Arch: "amd64"}, Path: bin}
}

// tenonApp requires Tenon through a local replace and links it.
func tenonApp(t *testing.T) (*project.Project, build.Result) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	return buildApp(t, map[string]string{
		"go.mod":  "module example.com/shop\n\ngo 1.27\n\nrequire github.com/smxgit/tenon v0.0.0\n\nreplace github.com/smxgit/tenon => " + root + "\n",
		"main.go": "package main\n\nimport \"github.com/smxgit/tenon/config\"\n\nfunc main() { println(config.InspectVar) }\n",
		"LICENSE": "Permission is hereby granted, free of charge, to any person obtaining a copy of this software, subject to the following conditions: The above copyright notice and this permission notice shall be included in all copies.\n",
	})
}

func TestRead(t *testing.T) {
	p, bin := tenonApp(t)
	d, err := Read(context.Background(), bin, p, "shop_1.0.0_linux_amd64.tar.gz", epoch)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(bin.Path)
	sum := sha256.Sum256(b)
	if d.Main.SHA256 != hex.EncodeToString(sum[:]) || d.Main.Kind != "application" || d.Main.Name != "example.com/shop" {
		t.Errorf("main %+v", d.Main)
	}
	if !slices.Equal(d.Main.Licenses, []string{"MIT"}) {
		t.Errorf("main licences %v", d.Main.Licenses)
	}
	if d.Name != "shop" || d.Archive != "shop_1.0.0_linux_amd64.tar.gz" || d.Target != bin.Target || !d.Created.Equal(epoch) {
		t.Errorf("document %+v", d)
	}
	if !strings.HasPrefix(d.Go.PURL, "pkg:golang/stdlib@1.27") || d.Go.Kind != "go" {
		t.Errorf("go %+v", d.Go)
	}
	var tenon *Component
	htmx := map[string]Component{} // the files of htmx.org, by sha256
	for i, c := range d.Deps {
		switch c.Name {
		case "github.com/smxgit/tenon":
			tenon = &d.Deps[i]
		case "htmx.org":
			htmx[c.SHA256] = c
		}
	}
	if tenon == nil || tenon.Version != "" || tenon.H1 != "" || tenon.PURL != "pkg:golang/github.com/smxgit/tenon" || !slices.Equal(tenon.Licenses, []string{"Apache-2.0"}) {
		t.Errorf("tenon %+v", tenon)
	}
	// htmx.min.js and hx-sse.min.js: two files of one package.
	for _, sum := range []string{"fd25ba3fe5e44768756f23862a6daa4f928192199a121e825e882e719bc8aabd", "650d88a96a017a50ca0e16ffcf8663ca9ebd12a7e2e73ab22086540e5924ce5f"} {
		c, ok := htmx[sum]
		if !ok || c.Kind != "asset" || c.PURL != "pkg:npm/htmx.org@4.0.2" || !slices.Equal(c.Licenses, []string{"0BSD"}) {
			t.Errorf("htmx file %s: %+v", sum, c)
		}
	}
	if !slices.IsSortedFunc(d.Deps, func(a, b Component) int { return strings.Compare(a.PURL, b.PURL) }) {
		t.Error("deps are not sorted")
	}
	if !slices.ContainsFunc(d.Settings, func(s [2]string) bool { return s[0] == "GOOS" }) {
		t.Errorf("settings %v", d.Settings)
	}
}

// TestReadPlain: a binary without Tenon has no Tenon assets, and no
// archive name when none carries it.
func TestReadPlain(t *testing.T) {
	p, bin := buildApp(t, map[string]string{"go.mod": "module example.com/plain\n\ngo 1.27\n", "main.go": "package main\n\nfunc main() {}\n"})
	d, err := Read(context.Background(), bin, p, "", epoch)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Deps) != 0 || d.Archive != "" || d.Main.Licenses != nil {
		t.Errorf("%+v", d)
	}
}
