// Package build writes an application's binaries: static, stripped and
// reproducible, for any target.
package build

import (
	"bytes"
	"context"
	"errors"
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
// static and any target builds from any host.
func Env(t project.Target) []string {
	env := append(os.Environ(), "CGO_ENABLED=0", "GOOS="+t.OS, "GOARCH="+t.Arch)
	if t.Variant != "" {
		switch t.Arch {
		case "arm":
			env = append(env, "GOARM="+strings.TrimPrefix(t.Variant, "v"))
		case "amd64":
			env = append(env, "GOAMD64="+t.Variant)
		case "arm64":
			env = append(env, "GOARM64="+t.Variant)
		}
	}
	return env
}

// FileName is the binary's name on t: name, or name.exe on Windows.
func FileName(name string, t project.Target) string {
	if t.OS == "windows" {
		return name + ".exe"
	}
	return name
}

// Binary builds the project for t into outDir/<os_arch>/<name>.
func Binary(ctx context.Context, p *project.Project, t project.Target, outDir string) (Result, error) {
	out := filepath.Join(outDir, t.Dir(), FileName(p.Name, t))
	if err := run(ctx, p, t, out, true); err != nil {
		return Result{}, err
	}
	fi, err := os.Stat(out)
	if err != nil {
		return Result{}, err
	}
	return Result{Target: t, Path: out, Size: fi.Size()}, nil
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
