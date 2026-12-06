package audit

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var known = []string{"weak-rand", "tls-insecure"}

func parse(t testing.TB, src string) (*token.FileSet, []*ast.File) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "/m/x.go", src, parser.ParseComments)
	if err != nil {
		t.Skip(err)
	}
	return fset, []*ast.File{f}
}

func TestAllows(t *testing.T) {
	fset, files := parse(t, "package x\n\n//tenon:allow weak-rand test fixture only\nvar a = 1\nvar b = 2 //tenon:allow tls-insecure\n//tenon:allow sql-magic because\n//tenon:allow\n")
	allows, findings := Allows(fset, files, known, "/m")
	if len(allows) != 1 || allows[0] != (Allow{Rule: "weak-rand", Reason: "test fixture only", File: "x.go", Line: 3, Alone: true}) {
		t.Errorf("allows %+v", allows)
	}
	var msgs []string
	for _, f := range findings {
		msgs = append(msgs, f.Message)
		if !f.Blocking || f.File != "x.go" {
			t.Errorf("finding %+v", f)
		}
	}
	all := strings.Join(msgs, "\n")
	for _, want := range []string{"needs a reason", `unknown rule "sql-magic"`, "names no rule"} {
		if !strings.Contains(all, want) {
			t.Errorf("findings lack %q:\n%s", want, all)
		}
	}
}

func TestApplySameLine(t *testing.T) {
	fs := []Finding{
		{Check: "rules", Rule: "weak-rand", File: "x.go", Line: 4},
		{Check: "rules", Rule: "tls-insecure", File: "x.go", Line: 4},
		{Check: "rules", Rule: "weak-rand", File: "x.go", Line: 9},
	}
	out := Apply(fs, []Allow{{Rule: "weak-rand", Reason: "r", File: "x.go", Line: 3, Alone: true}})
	if out[0].Allowed != "r" || out[1].Allowed != "" || out[2].Allowed != "" {
		t.Errorf("%+v", out)
	}
}

func FuzzAllows(f *testing.F) {
	f.Add("tenon:allow weak-rand reason")
	f.Add("tenon:allow")
	f.Fuzz(func(t *testing.T, c string) {
		if strings.ContainsAny(c, "\n\r") {
			return
		}
		fset, files := parse(t, "package x\n//"+c+"\n")
		Allows(fset, files, known, "/m")
	})
}

// TestAllowTrailing: a comment after code covers its own line only; a
// comment alone on its line covers the next one.
func TestAllowTrailing(t *testing.T) {
	src := "package x\n\nvar a = 1 //tenon:allow weak-rand only this line\nvar b = 2\n"
	dir := t.TempDir()
	file := filepath.Join(dir, "x.go")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, file, nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	allows, _ := Allows(fset, []*ast.File{f}, known, dir)
	if len(allows) != 1 || allows[0].Alone {
		t.Fatalf("%+v", allows)
	}
	out := Apply([]Finding{{Rule: "weak-rand", File: "x.go", Line: 3}, {Rule: "weak-rand", File: "x.go", Line: 4}}, allows)
	if out[0].Allowed == "" || out[1].Allowed != "" {
		t.Errorf("%+v", out)
	}
}
