package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runCLI(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	var out, errOut strings.Builder
	err := run(context.Background(), args, &out, &errOut)
	return out.String(), errOut.String(), err
}

func TestCommands(t *testing.T) {
	if out, _, err := runCLI(t, "help"); err != nil || !strings.Contains(out, "  dev ") || !strings.Contains(out, "  new app ") {
		t.Fatalf("help: %v %q", err, out)
	}
	if out, _, err := runCLI(t, "version"); err != nil || !strings.HasPrefix(out, "tenon ") {
		t.Fatalf("version: %v %q", err, out)
	}
	if _, _, err := runCLI(t, "deploy"); err == nil || !strings.Contains(err.Error(), `unknown command "deploy"`) {
		t.Fatalf("unknown command: %v", err)
	}
	if _, _, err := runCLI(t); err == nil {
		t.Fatal("no command: no error")
	}
	if _, _, err := runCLI(t, "dev", "--", "NOT_A_PAIR"); err == nil || !strings.Contains(err.Error(), "KEY=value") {
		t.Fatalf("dev env: %v", err)
	}
}

func TestNewErrors(t *testing.T) {
	dir := t.TempDir()
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"new", "lib", "x"}, `only kind is "app"`},
		{[]string{"new", "app"}, "give one directory"},
		{[]string{"new", "app", "a", "b"}, "give one directory"},
		{[]string{"new", "app", filepath.Join(dir, "x"), "--with", "react", "--tenon", "v0.2.0"}, `unknown --with option "react"`},
		{[]string{"new", "app", filepath.Join(dir, "y"), "--tenon", dir}, "not a version and not a module directory"},
		{[]string{"new", "app", filepath.Join(dir, "z"), "--tenon", "v0.2.0", "--module", "bad path"}, "invalid character"},
	}
	for _, tt := range tests {
		if _, _, err := runCLI(t, tt.args...); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%v: err = %v, want %q", tt.args, err, tt.want)
		}
	}
}

func TestNewWritesProject(t *testing.T) {
	repo, _ := filepath.Abs("../..")
	dir := filepath.Join(t.TempDir(), "shop")
	// Flags after the directory are accepted.
	out, _, err := runCLI(t, "new", "app", dir, "--tenon", repo, "--no-deps", "--module", "example.com/shop")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Created "+dir+" (example.com/shop)") || !strings.Contains(out, "go tool tenon dev") {
		t.Fatalf("output: %q", out)
	}
	mod, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(mod), "replace github.com/smxgit/tenon => "+repo) {
		t.Fatalf("go.mod:\n%s", mod)
	}
}

func TestReleasable(t *testing.T) {
	for v, want := range map[string]bool{
		"v0.2.0": true, "v0.1.1-0.20261205152328-641ddb55c382": true,
		"v0.1.1-0.20261205152328-641ddb55c382+dirty": false, "(devel)": false, "": false,
	} {
		if releasable(v) != want {
			t.Errorf("releasable(%q) = %v", v, !want)
		}
	}
}
