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

func TestCertCommand(t *testing.T) {
	dir := t.TempDir() + "/ca"
	var out, errb strings.Builder
	if err := certCmd(context.Background(), []string{"install", "-dir", dir, "-dry-run"}, nil, &out, &errb); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "would create a local CA") {
		t.Fatal(out.String())
	}
	if _, err := os.Stat(dir); err == nil {
		t.Fatal("dry run created the CA")
	}
	// Creating, then declining the trust store change (or, on a system
	// whose store is unknown, stopping there): nothing is ever run.
	out.Reset()
	err := certCmd(context.Background(), []string{"install", "-dir", dir, "-domain", "corp.example"}, strings.NewReader("n\n"), &out, &errb)
	if err == nil || !strings.Contains(out.String(), "created the local CA") {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if _, err := os.Stat(dir + "/rootCA.pem"); err != nil {
		t.Fatal(err)
	}
	if err := certCmd(context.Background(), []string{"install", "-dir", dir, "-domain", "x.example", "-dry-run"}, nil, &out, &errb); err == nil {
		t.Fatal("-domain on an existing CA accepted")
	}
	out.Reset()
	if err := certCmd(context.Background(), []string{"path", "-dir", dir}, nil, &out, &errb); err != nil || strings.TrimSpace(out.String()) != dir {
		t.Fatalf("path = %q %v", out.String(), err)
	}
}

func TestGenerateCheck(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.27\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "in.go"), []byte("package x\n\ntype In struct {\n\tID int `path:\"id\"`\n}\n"), 0o644)
	var out strings.Builder
	err := run(context.Background(), []string{"generate", "--check", dir}, &out, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "out of date") || !strings.Contains(out.String(), "stale") {
		t.Errorf("err %v, out %q", err, out.String())
	}
	if err := run(context.Background(), []string{"generate", dir}, &strings.Builder{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"generate", "--check", dir}, &out, &strings.Builder{}); err != nil {
		t.Errorf("after generate: %v", err)
	}
}
