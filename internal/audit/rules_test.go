package audit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// wants reads the "// want <rule>" markers of the Go files in dir.
func wants(t *testing.T, dir string) []string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	var out []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if _, rule, ok := strings.Cut(line, "// want "); ok {
				out = append(out, fmt.Sprintf("%s:%d %s", filepath.Base(f), i+1, strings.TrimSpace(rule)))
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestRules(t *testing.T) {
	pkgs, findings, err := LoadPackages(context.Background(), "testdata/cases")
	if err != nil || len(findings) != 0 {
		t.Fatalf("%v %+v", err, findings)
	}
	var got []string
	for _, f := range Rules(pkgs) {
		if f.Check != "rules" || !f.Blocking || f.Message == "" {
			t.Errorf("finding %+v", f)
		}
		got = append(got, fmt.Sprintf("%s:%d %s", f.File, f.Line, f.Rule))
	}
	slices.Sort(got)
	want := wants(t, "testdata/cases")
	if !slices.Equal(got, want) {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}
