package build

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"os"
	"os/exec"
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

// last is the value a process sees for key in env: the last one wins.
func last(env []string, key string) (string, bool) {
	for i := len(env) - 1; i >= 0; i-- {
		if v, ok := strings.CutPrefix(env[i], key+"="); ok {
			return v, true
		}
	}
	return "", false
}

func TestEnvIgnoresUserSettings(t *testing.T) {
	t.Setenv("GOAMD64", "v3")
	t.Setenv("GOARM", "5")
	t.Setenv("GOFLAGS", "-race")
	t.Setenv("GOEXPERIMENT", "arenas")
	t.Setenv("GOWORK", "/somewhere/go.work")
	env := Env(project.Target{OS: "linux", Arch: "amd64"})
	for key, want := range map[string]string{"GOAMD64": "", "GOARM": "", "GOARM64": "", "GOFLAGS": "", "GOEXPERIMENT": "", "GOWORK": "off"} {
		if v, ok := last(env, key); !ok || v != want {
			t.Errorf("%s = %q (set %v), want %q", key, v, ok, want)
		}
	}
}

func TestBinaryReproducibleInGit(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	p := app(t)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-qm", "init"}, {"tag", "v1.0.0"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = p.Dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	var outs [][]byte
	for range 2 {
		r, err := Binary(context.Background(), p, project.Target{OS: "linux", Arch: "amd64"}, filepath.Join(p.Dir, "dist"))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(r.Path)
		outs = append(outs, b)
	}
	if !bytes.Equal(outs[0], outs[1]) || !bytes.Contains(outs[1], []byte("v1.0.0")) || bytes.Contains(outs[1], []byte("+dirty")) {
		t.Fatal("the second build differs or is +dirty: dist/ must not count as a change")
	}
	if _, err := Binary(context.Background(), p, project.Target{OS: "linux", Arch: "amd64"}, p.Dir); err == nil {
		t.Error("an output directory that is the module itself was accepted")
	}
}

func TestBinaryKeepsForeignDirectories(t *testing.T) {
	if testing.Short() {
		t.Skip("builds binaries")
	}
	p := app(t)
	mine := t.TempDir()
	os.WriteFile(filepath.Join(mine, "tool"), []byte("mine"), 0o755)
	if _, err := Binary(context.Background(), p, project.Target{OS: "linux", Arch: "amd64"}, mine); err == nil {
		t.Fatal("built into a directory with files of its own")
	}
	if Owns(mine) {
		t.Error("a directory with files of its own was marked as an output directory")
	}
	empty := t.TempDir()
	if _, err := Binary(context.Background(), p, project.Target{OS: "linux", Arch: "amd64"}, empty); err != nil || !Owns(empty) {
		t.Errorf("empty directory: %v, owned %v", err, Owns(empty))
	}
	if err := CheckOut(p, filepath.Dir(p.Dir)); err == nil {
		t.Error("CheckOut accepted a directory that contains the module")
	}
}
