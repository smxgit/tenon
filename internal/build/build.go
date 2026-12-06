// Package build writes an application's binaries: static, stripped and
// reproducible, for any target.
package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/smxgit/tenon/internal/project"
)

// Result is a binary written by [Binary].
type Result struct {
	Target project.Target
	Path   string
	Size   int64
}

// CommandError is a failed go command: its output says why.
type CommandError struct {
	Output []byte
}

// Error returns the output of the go command.
func (e *CommandError) Error() string {
	return strings.TrimSpace(string(e.Output))
}

// Args returns the go build arguments that write the project's binary to
// out. stripped leaves out symbols and debug information (-s -w); the
// build id is always empty, so that the same sources give the same bytes.
func Args(p *project.Project, out string, stripped bool) []string {
	args := []string{"build", "-trimpath", "-buildvcs=true"}
	tags := p.Build.Tags
	if p.Build.TZData {
		tags = append([]string{"timetzdata"}, tags...)
	}
	if len(tags) > 0 {
		args = append(args, "-tags", strings.Join(tags, ","))
	}
	ldflags := "-ldflags=-buildid="
	if stripped {
		ldflags = "-ldflags=-s -w -buildid="
	}
	return append(args, ldflags, "-o", out, p.Build.Main)
}

// Env returns the environment of a build for t: cgo off, so the binary is
// static and any target builds from any host. Settings of the user's
// environment that would change the bytes are cleared: microarchitecture
// levels (the target's variant sets them), GOFLAGS, GOEXPERIMENT, and
// go.work files (GOWORK=off): the module alone decides what is built.
func Env(t project.Target) []string {
	var arm, amd64, arm64 string
	switch t.Arch {
	case "arm":
		arm = strings.TrimPrefix(t.Variant, "v")
	case "amd64":
		amd64 = t.Variant
	case "arm64":
		arm64 = t.Variant
	}
	return append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t.OS, "GOARCH="+t.Arch,
		"GOARM="+arm, "GOAMD64="+amd64, "GOARM64="+arm64,
		"GOFLAGS=", "GOEXPERIMENT=", "GOWORK=off")
}

// FileName is the binary's name on t: name, or name.exe on Windows.
func FileName(name string, t project.Target) string {
	if t.OS == "windows" {
		return name + ".exe"
	}
	return name
}

// Binary builds the project for t into outDir/<os_arch>/<name>, and
// refuses a binary that holds dev mode code (CheckNoDevmode). outDir
// gets a .gitignore that ignores it: otherwise git sees the first binary
// as a change, and the next build is stamped +dirty.
func Binary(ctx context.Context, p *project.Project, t project.Target, outDir string) (Result, error) {
	if err := Prepare(p, outDir); err != nil {
		return Result{}, err
	}
	out := filepath.Join(outDir, t.Dir(), FileName(p.Name, t))
	if err := run(ctx, p, t, out, true); err != nil {
		return Result{}, err
	}
	if err := CheckNoDevmode(out); err != nil {
		os.Remove(out)
		return Result{}, err
	}
	fi, err := os.Stat(out)
	if err != nil {
		return Result{}, err
	}
	return Result{Target: t, Path: out, Size: fi.Size()}, nil
}

// Unstripped builds the binary of t at out as Binary does, keeping its
// symbol table: govulncheck reads it to tell which functions are linked.
func Unstripped(ctx context.Context, p *project.Project, t project.Target, out string) error {
	return run(ctx, p, t, out, false)
}

// run runs go build; out is made absolute, as go runs in the project.
func run(ctx context.Context, p *project.Project, t project.Target, out string, stripped bool) error {
	out, err := filepath.Abs(out)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "go", Args(p, out, stripped)...)
	cmd.Dir, cmd.Env = p.Dir, Env(t)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return &CommandError{Output: buf.Bytes()}
		}
		return err
	}
	return nil
}

// CheckOut refuses an output directory that is the module or contains
// it: tenon release empties its output directory.
func CheckOut(p *project.Project, outDir string) error {
	mod, err := filepath.Abs(p.Dir)
	if err != nil {
		return err
	}
	out, err := filepath.Abs(outDir)
	if err != nil {
		return err
	}
	// The module is out itself, or below it, when the path from out to the
	// module does not go up.
	if rel, err := filepath.Rel(out, mod); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("output directory %s contains the module: use a directory of its own, such as dist", outDir)
	}
	return nil
}

// Prepare creates outDir with a .gitignore that ignores everything in it
// and marks it as an output directory. A directory that holds files of
// its own is refused: tenon release would empty it.
func Prepare(p *project.Project, outDir string) error {
	if err := CheckOut(p, outDir); err != nil {
		return err
	}
	out, _ := filepath.Abs(outDir)
	if !Owns(out) {
		entries, err := os.ReadDir(out)
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			return fmt.Errorf("%s has files that tenon build did not write: choose another --out, or empty it", outDir)
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	ignore := filepath.Join(out, ".gitignore")
	if _, err := os.Stat(ignore); errors.Is(err, fs.ErrNotExist) {
		return os.WriteFile(ignore, []byte(ignoreMarker+"\n*\n"), 0o644)
	}
	return nil
}

const ignoreMarker = "# Written by tenon build: build outputs are not sources."

// Owns reports whether dir is an output directory of tenon build: absent,
// or holding the .gitignore it writes. tenon release only empties those.
func Owns(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if errors.Is(err, fs.ErrNotExist) {
		_, err := os.Stat(dir)
		return errors.Is(err, fs.ErrNotExist)
	}
	return err == nil && strings.HasPrefix(string(b), ignoreMarker)
}
