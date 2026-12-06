package build

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/project"
)

func TestArgs(t *testing.T) {
	p := &project.Project{Name: "app", Build: project.Build{Main: ".", TZData: true}}
	want := []string{"build", "-trimpath", "-buildvcs=true", "-tags", "timetzdata", "-ldflags=-s -w -buildid=", "-o", "OUT", "."}
	if got := Args(p, "OUT", true); !slices.Equal(got, want) {
		t.Errorf("Args = %q", got)
	}
	p.Build.TZData, p.Build.Tags, p.Build.Main = false, []string{"netgo"}, "./cmd/app"
	want = []string{"build", "-trimpath", "-buildvcs=true", "-tags", "netgo", "-ldflags=-buildid=", "-o", "OUT", "./cmd/app"}
	if got := Args(p, "OUT", false); !slices.Equal(got, want) {
		t.Errorf("Args = %q", got)
	}
	p.Build.Tags = nil
	if got := Args(p, "OUT", true); slices.Contains(got, "-tags") {
		t.Errorf("Args without tags = %q", got)
	}
}

func TestEnv(t *testing.T) {
	for target, want := range map[string]string{"linux/arm/v7": "GOARM=7", "linux/amd64/v3": "GOAMD64=v3", "linux/arm64/v8.2": "GOARM64=v8.2", "windows/amd64": "GOOS=windows"} {
		tg, err := project.ParseTarget(target)
		if err != nil {
			t.Fatal(err)
		}
		env := Env(tg)
		if !slices.Contains(env, want) || !slices.Contains(env, "CGO_ENABLED=0") {
			t.Errorf("%s: env lacks %s", target, want)
		}
	}
}

// app copies testdata/app into a new directory and loads it.
func app(t *testing.T) *project.Project {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("testdata/app")); err != nil {
		t.Fatal(err)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBinaryReproducible(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	linux := project.Target{OS: "linux", Arch: "amd64"}
	var outs [][]byte
	for range 2 {
		p := app(t)
		r, err := Binary(context.Background(), p, linux, filepath.Join(p.Dir, "dist"))
		if err != nil {
			t.Fatal(err)
		}
		if r.Path != filepath.Join(p.Dir, "dist", "linux_amd64", "app") || r.Size == 0 {
			t.Fatalf("%+v", r)
		}
		b, err := os.ReadFile(r.Path)
		if err != nil {
			t.Fatal(err)
		}
		outs = append(outs, b)
	}
	if !bytes.Equal(outs[0], outs[1]) {
		t.Fatal("two builds of the same sources differ")
	}
	f, err := elf.NewFile(bytes.NewReader(outs[0]))
	if err != nil {
		t.Fatal(err)
	}
	if f.Section(".symtab") != nil {
		t.Error("the binary has a symbol table")
	}
	p := app(t)
	r, err := Binary(context.Background(), p, project.Target{OS: "windows", Arch: "amd64"}, filepath.Join(p.Dir, "dist"))
	if err != nil || !strings.HasSuffix(r.Path, filepath.Join("windows_amd64", "app.exe")) {
		t.Fatalf("windows: %+v %v", r, err)
	}
}

func TestBinaryCompileError(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	p := app(t)
	if err := os.WriteFile(filepath.Join(p.Dir, "main.go"), []byte("package main\n\nfunc main() {\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Binary(context.Background(), p, project.Target{OS: "linux", Arch: "amd64"}, t.TempDir())
	var ce *CommandError
	if !errors.As(err, &ce) || !strings.Contains(err.Error(), "main.go:") {
		t.Fatalf("err = %v", err)
	}
}
