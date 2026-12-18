package gen

import (
	"bytes"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	entries, err := os.ReadDir(from)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(to, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestGolden generates the notes package, compares the output with the
// golden file, then compiles and tests the package against this module.
func TestGolden(t *testing.T) {
	dir := moduleDir(t)
	copyDir(t, "testdata/notes", dir)
	changed, err := Dir(dir)
	if err != nil || !changed {
		t.Fatalf("Dir = %v, %v", changed, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	golden := "testdata/notes.golden"
	if *update {
		if err := os.WriteFile(golden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("generated code differs from %s (go test -update):\n%s", golden, got)
	}
	// A second run changes nothing.
	if changed, err := Dir(dir); err != nil || changed {
		t.Fatalf("second Dir = %v, %v", changed, err)
	}

	if testing.Short() {
		t.Skip("compiles a package")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	// The package's tests run with their own TMPDIR, which they must
	// leave empty: a multipart form they parse is removed.
	tmp := t.TempDir()
	for _, args := range [][]string{{"vet", "."}, {"test", "-count=1", "."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off")
		if args[0] == "test" {
			cmd.Args = append(cmd.Args, "-args", "-tmpdir="+tmp)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("the notes tests left temporary files: %v", left)
	}
}

func TestRemovesStaleFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.go", "package a\n")
	write(t, dir, FileName, header+"\npackage a\n")
	if changed, err := Dir(dir); err != nil || !changed {
		t.Fatalf("Dir = %v, %v", changed, err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); !os.IsNotExist(err) {
		t.Fatal("stale file kept")
	}
	// A hand-written file of the same name is never touched.
	write(t, dir, "b.go", "package a\ntype In struct{ X string `query:\"x\"` }\n")
	write(t, dir, FileName, "package a\n")
	if _, err := Dir(dir); err == nil || !strings.Contains(err.Error(), "not written by tenon generate") {
		t.Fatalf("err = %v", err)
	}
}

// moduleDir returns a temporary module that requires this one, so that
// the generator can type-check packages written in it.
func moduleDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	root, _ := filepath.Abs("../..")
	write(t, dir, "go.mod", "module example.com/notes\n\ngo 1.27\n\nrequire github.com/smxgit/tenon v0.0.0\n\nreplace github.com/smxgit/tenon => "+root+"\n")
	t.Setenv("GOFLAGS", "-mod=mod")
	t.Setenv("GOWORK", "off")
	return dir
}

func write(t *testing.T, dir, name, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestErrors(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"two sources":      {"type In struct{ X string `query:\"x\" form:\"x\"` }", "one source tag per field"},
		"unknown rule":     {"type In struct{ X string `query:\"x\" validate:\"wat\"`}", "unknown rule"},
		"min on bool":      {"type In struct{ X bool `query:\"x\" validate:\"min=1\"`}", "applies to strings, lists and numbers"},
		"bad min":          {"type In struct{ X int `query:\"x\" validate:\"min=a\"`}", "needs an integer"},
		"email on int":     {"type In struct{ X int `query:\"x\" validate:\"email\"`}", "applies to strings"},
		"unexported field": {"type In struct{ x string `query:\"x\"`}", "must be exported"},
		"list in path":     {"type In struct{ X []string `path:\"x\"`}", "lists come from query or form"},
		"map in query":     {"type In struct{ X map[string]int `query:\"x\"`}", "unsupported type map[string]int"},
		"default json":     {"type In struct{ X string `json:\"x\" default:\"a\"`}", "default applies to"},
		"embedded":         {"type B struct{}\ntype In struct{ B `query:\"b\"` }", "embedded fields"},
		"trim on json":     {"type In struct{ X string `json:\"x\" validate:\"trim\"`}", "trim applies"},
		"verb":             {"type C struct{}\n//tenon:fetch /x\nfunc (C) H(context.Context, int) (int, error) { return 0, nil }", "expected //tenon:get"},
		"no path":          {"type C struct{}\n//tenon:get\nfunc (C) H(context.Context, int) (int, error) { return 0, nil }", "expected //tenon:get"},
		"relative path":    {"type C struct{}\n//tenon:get x\nfunc (C) H(context.Context, int) (int, error) { return 0, nil }", "must start with /"},
		"bad option":       {"type C struct{}\n//tenon:get /x admin\nfunc (C) H(context.Context, int) (int, error) { return 0, nil }", "unknown option"},
		"not handler":      {"type C struct{}\n//tenon:get /x\nfunc (C) H() {}", "a route handler is"},
		"unexported":       {"type C struct{}\n//tenon:get /x\nfunc (C) h(context.Context, int) (int, error) { return 0, nil }", "must be exported"},
		"function":         {"//tenon:get /x\nfunc H(context.Context, int) (int, error) { return 0, nil }", "methods of a controller"},
		"empty ctrl":       {"//tenon:controller /x\ntype C struct{}", "needs methods"},
		"own Routes":       {"type C struct{}\n//tenon:get /x\nfunc (C) H(context.Context, int) (int, error) { return 0, nil }\nfunc (C) Routes(any) {}", "its own Routes"},
		"type dir":         {"//tenon:get /x\ntype C struct{}", "only //tenon:controller"},
		"both validate":    {"type In struct{ X string `query:\"x\" validate:\"required\"`}\nfunc (*In) Validate() error { return nil }", "its own Validate"},
		"file no maxsize":  {"type In struct{ F web.Upload `file:\"f\" validate:\"types=image/png\"` }", "file fields need maxsize"},
		"file no types":    {"type In struct{ F web.Upload `file:\"f\" validate:\"maxsize=1MB\"` }", "file fields need types"},
		"files no max":     {"type In struct{ F []web.Upload `file:\"f\" validate:\"maxsize=1MB,types=image/png\"` }", "a list of files needs max"},
		"file html":        {"type In struct{ F web.Upload `file:\"f\" validate:\"maxsize=1MB,types=text/html\"` }", "text/html is never accepted"},
		"file bad type":    {"type In struct{ F web.Upload `file:\"f\" validate:\"maxsize=1MB,types=png\"` }", "is not a media type"},
		"file bad size":    {"type In struct{ F web.Upload `file:\"f\" validate:\"maxsize=5XB,types=image/png\"` }", "invalid size"},
		"file on string":   {"type In struct{ F string `file:\"f\"` }", "file fields are web.Upload or []web.Upload"},
		"upload in form":   {"type In struct{ F web.Upload `form:\"f\"` }", "web.Upload fields use the file tag"},
		"file max on one":  {"type In struct{ F web.Upload `file:\"f\" validate:\"max=2,maxsize=1MB,types=image/png\"` }", "applies to a list of files"},
		"file min":         {"type In struct{ F []web.Upload `file:\"f\" validate:\"min=1,max=2,maxsize=1MB,types=image/png\"` }", "applies to strings, lists and numbers"},
		"file overflow":    {"type In struct{ F []web.Upload `file:\"f\" validate:\"max=1000000000,maxsize=100GB,types=image/png\"` }", "overflows"},
		"file and json":    {"type In struct{ F web.Upload `file:\"f\" validate:\"maxsize=1MB,types=image/png\"`; N string `json:\"n\"` }", "reads both a JSON body and files"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := moduleDir(t)
			write(t, dir, "a.go", "package a\nimport (\"context\"; \"github.com/smxgit/tenon/web\")\nvar _ context.Context\nvar _ web.Upload\n"+c.src+"\n")
			_, err := Generate(dir)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
			if !strings.Contains(err.Error(), "a.go:") {
				t.Errorf("error lacks a position: %v", err)
			}
		})
	}
}

func TestNothingToGenerate(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.go", "package a\ntype Out struct{ M string `json:\"m\"` }\n")
	write(t, dir, "a_test.go", "package a\ntype T struct{ X string `query:\"x\"` }\n")
	if src, err := Generate(dir); err != nil || src != nil {
		t.Fatalf("Generate = %q, %v", src, err)
	}
}

func TestCheck(t *testing.T) {
	dir := moduleDir(t)
	copyDir(t, "testdata/notes", dir)
	out := filepath.Join(dir, FileName)
	stale, err := Check(dir)
	if err != nil || len(stale) != 1 || stale[0] != out {
		t.Fatalf("Check before generation = %q, %v", stale, err)
	}
	if _, err := os.Stat(out); err == nil {
		t.Fatal("Check wrote the file")
	}
	if _, err := Tree(dir); err != nil {
		t.Fatal(err)
	}
	if stale, err := Check(dir); err != nil || len(stale) != 0 {
		t.Fatalf("Check after generation = %q, %v", stale, err)
	}
	b, _ := os.ReadFile(out)
	os.WriteFile(out, append(b, []byte("// edited\n")...), 0o644)
	if stale, err := Check(dir); err != nil || len(stale) != 1 {
		t.Fatalf("Check of an edited file = %q, %v", stale, err)
	}
}

// TestGenJobArgs: the argument types of jobs.Define get codecs, so that
// Enqueue does no reflection.
func TestGenJobArgs(t *testing.T) {
	dir := moduleDir(t)
	write(t, dir, "jobs.go", `package notes

import (
	"context"

	"github.com/smxgit/tenon/jobs"
)

type WelcomeArgs struct {
	UserID string
	Count  int
}

func wire(q *jobs.Queue) {
	jobs.Define(q, "welcome", func(ctx context.Context, in WelcomeArgs) error { return nil })
	jobs.Define(q, "count", func(ctx context.Context, n int) error { return nil })
}
`)
	if ch, err := Dir(dir); err != nil || !ch {
		ents, _ := os.ReadDir(dir)
		t.Fatalf("Dir = %v, %v; files %v", ch, err, ents)
	}
	b, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	if !strings.Contains(got, "func tenonEncodeWelcomeArgs(") || !strings.Contains(got, "web.RegisterJSON(web.JSONCodec[WelcomeArgs]{") {
		t.Errorf("no codec for WelcomeArgs:\n%s", got)
	}
	if strings.Contains(got, "JSONCodec[int]") {
		t.Errorf("a codec for int, which web registers:\n%s", got)
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{"1B": 1, "5MB": 5 << 20, "2GB": 2 << 30, "3KB": 3 << 10} {
		if got, err := parseSize(in); err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"10", "-1MB", "0MB", "1.5MB", "MB", "1 MB", "99999999999GB"} {
		if _, err := parseSize(in); err == nil {
			t.Errorf("parseSize(%q) succeeded", in)
		}
	}
}

func FuzzParseSize(f *testing.F) {
	f.Add("5MB")
	f.Add("-1GB")
	f.Fuzz(func(t *testing.T, s string) {
		if n, err := parseSize(s); err == nil && n <= 0 {
			t.Fatalf("parseSize(%q) = %d", s, n)
		}
	})
}
