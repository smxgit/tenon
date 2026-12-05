package scaffold

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestWriteHTML(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	got, err := Write(Options{Dir: dir, Module: "example.com/shop", TenonVersion: "v0.2.0"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		".gitignore", "README.md", "api.go",
		"config/application-dev.yaml", "config/application-prod.yaml", "config/application.yaml",
		"go.mod", "main.go", "main_test.go", "pages.go", "static/app.css",
		"templates/home.html", "templates/layout.html", "zz_tenon_gen.go",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("files = %v", got)
	}
	mod, _ := os.ReadFile(filepath.Join(dir, "go.mod"))
	for _, s := range []string{"module example.com/shop\n", "require github.com/smxgit/tenon v0.2.0\n", "tool github.com/smxgit/tenon/cmd/tenon\n"} {
		if !strings.Contains(string(mod), s) {
			t.Errorf("go.mod lacks %q:\n%s", s, mod)
		}
	}
	if strings.Contains(string(mod), "replace") {
		t.Errorf("unexpected replace:\n%s", mod)
	}
	layout, _ := os.ReadFile(filepath.Join(dir, "templates/layout.html"))
	if !strings.Contains(string(layout), "<title>shop</title>") || !strings.Contains(string(layout), "{{.Head}}") {
		t.Errorf("layout:\n%s", layout)
	}
	ignore, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if !strings.HasPrefix(string(ignore), "/shop\n") {
		t.Errorf(".gitignore:\n%s", ignore)
	}

	if _, err := Write(Options{Dir: dir, Module: "example.com/shop", TenonVersion: "v0.2.0"}); err == nil {
		t.Fatal("Write into a non-empty directory: no error")
	}
}

func TestWriteTempl(t *testing.T) {
	dir := t.TempDir()
	got, err := Write(Options{Dir: dir, Module: "shop", TenonVersion: "v0.2.0", Templ: true})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(got, " "), "views.templ") || strings.Contains(strings.Join(got, " "), "templates/") {
		t.Fatalf("files = %v", got)
	}
	if s := Steps(Options{Templ: true}); s[0][1] != "get" || s[1][2] != "templ" || s[2][1] != "mod" {
		t.Fatalf("steps = %v", s)
	}
}

func TestCheckModule(t *testing.T) {
	for _, m := range []string{"shop", "example.com/shop", "github.com/a-b/c_d.e~f/v2"} {
		if err := checkModule(m); err != nil {
			t.Errorf("checkModule(%q) = %v", m, err)
		}
	}
	for _, m := range []string{"", "/shop", "shop/", "a//b", "../x", "a/./b", ".hidden", "a b", "a;b", "é"} {
		if err := checkModule(m); err == nil {
			t.Errorf("checkModule(%q) accepted", m)
		}
	}
}

// TestGeneratedProjectPasses builds and tests a generated project against
// this repository.
func TestGeneratedProjectPasses(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a project")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Dir: t.TempDir(), Module: "example.com/shop", TenonVersion: "v0.0.0", Replace: repo}
	if _, err := Write(o); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := Finish(context.Background(), o, &out); err != nil {
		t.Fatalf("Finish: %v\n%s", err, out.String())
	}
	for _, args := range [][]string{{"go", "vet", "./..."}, {"go", "test", "./..."}, {"go", "tool", "tenon", "version"}} {
		cmd := exec.Command(args[0], args[1:]...)
		cmd.Dir = o.Dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", strings.Join(args, " "), err, b)
		}
	}
}
