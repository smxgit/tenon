package devbuild

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseGo(t *testing.T) {
	out := `# example.com/bad/sub
sub/sub.go:4:9: too many return values
	have (number)
	want ()
# example.com/bad
./main.go:3:1: syntax error: unexpected EOF, expected }
main.go:2:8: package nope/x is not in std (/usr/local/go/src/nope/x)
/abs/project/views/home.templ:7: unexpected token
go: downloading example.com/x v1.0.0
note: module requires Go 1.99
`
	got := ParseGo(out, "/abs/project")
	want := []Diagnostic{
		{"sub/sub.go", 4, 9, "too many return values\nhave (number)\nwant ()"},
		{"main.go", 3, 1, "syntax error: unexpected EOF, expected }"},
		{"main.go", 2, 8, "package nope/x is not in std (/usr/local/go/src/nope/x)"},
		{"views/home.templ", 7, 0, "unexpected token"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ParseGo =\n%#v\nwant\n%#v", got, want)
	}
	if d := ParseGo("/elsewhere/x.go:1:1: boom", "/abs/project"); d[0].File != "/elsewhere/x.go" {
		t.Fatalf("outside path = %q", d[0].File)
	}
}

func FuzzParseGo(f *testing.F) {
	f.Add("./main.go:3:1: syntax error\n\tmore\n", "/p")
	f.Add("a.go:0:0: x\nb.go:99999999999999999999:1: y", "/")
	f.Add("\t\n#\n:1:2: x", "")
	f.Fuzz(func(t *testing.T, out, dir string) {
		for _, d := range ParseGo(out, dir) {
			if d.Line <= 0 || d.File == "" {
				t.Fatalf("bad diagnostic %+v", d)
			}
		}
	})
}

// project writes a module into a temporary directory.
func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/p\n\ngo 1.27\n"
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestGoBuild(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	ctx := context.Background()
	dir := project(t, map[string]string{"main.go": "package main\n\nfunc main() {}\n"})
	bin := filepath.Join(t.TempDir(), "app")
	if err := GoBuild(ctx, dir, ".", bin, nil); err != nil {
		t.Fatalf("GoBuild: %v", err)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatalf("binary missing: %v", err)
	}

	bad := project(t, map[string]string{"main.go": "package main\n\nfunc main() {\n\tx := 1\n}\n"})
	err := GoBuild(ctx, bad, ".", bin, nil)
	be, ok := errors.AsType[*Error](err)
	if !ok {
		t.Fatalf("err = %v, want *Error", err)
	}
	if len(be.Diags) != 1 || be.Diags[0].File != "main.go" || be.Diags[0].Line != 4 ||
		!strings.Contains(be.Diags[0].Msg, "declared and not used") {
		t.Fatalf("diags = %+v\noutput %s", be.Diags, be.Output)
	}
	if !strings.HasPrefix(be.Error(), "go build: main.go:4: ") {
		t.Fatalf("Error() = %q", be.Error())
	}

	root, err := os.OpenRoot(bad)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	ex := Excerpt(root, be.Diags[0], 1)
	if want := []Line{{3, "func main() {"}, {4, "\tx := 1"}, {5, "}"}}; !reflect.DeepEqual(ex, want) {
		t.Fatalf("Excerpt = %+v", ex)
	}
}

func TestExcerptStaysInRoot(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.go")
	os.WriteFile(outside, []byte("package secret\n"), 0o644)
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	rel, _ := filepath.Rel(dir, outside)
	for _, file := range []string{outside, filepath.ToSlash(rel)} {
		if ex := Excerpt(root, Diagnostic{File: file, Line: 1}, 2); ex != nil {
			t.Fatalf("Excerpt(%q) read outside the project: %+v", file, ex)
		}
	}
}

func TestRunErrors(t *testing.T) {
	err := Run(context.Background(), t.TempDir(), nil, "missing", nil, "tenon-no-such-command")
	if e, ok := errors.AsType[*Error](err); !ok || !strings.HasPrefix(e.Error(), "missing: ") {
		t.Fatalf("err = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Run(ctx, t.TempDir(), nil, "cancelled", nil, "go", "version"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Run = %v", err)
	}
}

func TestTemplCommand(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dir := project(t, map[string]string{})
	if c := TemplCommand(dir); c != nil {
		t.Fatalf("no templ: %v", c)
	}
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.27\n\ntool github.com/a-h/templ/cmd/templ\n"), 0o644)
	if c := TemplCommand(dir); !reflect.DeepEqual(c, []string{"go", "tool", "templ", "generate"}) {
		t.Fatalf("tool templ: %v", c)
	}
}

func TestGoBuildTags(t *testing.T) {
	dir := project(t, map[string]string{
		"main.go":   "package main\n\nvar word = \"plain\"\n\nfunc main() { println(word) }\n",
		"tagged.go": "//go:build tenondev\n\npackage main\n\nfunc init() { word = \"tagged\" }\n",
	})
	bin := filepath.Join(t.TempDir(), "app")
	if err := GoBuild(context.Background(), dir, ".", bin, nil, "tenondev"); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "tagged" {
		t.Errorf("output %q, err %v", out, err)
	}
}
