// Package devbuild runs the build steps of dev mode (go build, templ
// generate, Tailwind) and turns their output into diagnostics that the
// error page can show.
package devbuild

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Diagnostic is one error located in a source file. File is relative to the
// project directory and slash-separated when the file is inside it.
type Diagnostic struct {
	File      string
	Line, Col int
	Msg       string
}

// Error is a failed build step.
type Error struct {
	Step   string       // "go build", "templ generate"…
	Output string       // combined output, as printed
	Diags  []Diagnostic // located errors, possibly empty
	Err    error        // the process error
}

func (e *Error) Error() string {
	if len(e.Diags) > 0 {
		d := e.Diags[0]
		return e.Step + ": " + d.File + ":" + strconv.Itoa(d.Line) + ": " + d.Msg
	}
	if out := strings.TrimSpace(e.Output); out != "" {
		first, _, _ := strings.Cut(out, "\n")
		return e.Step + ": " + first
	}
	return e.Step + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// maxOutput caps the captured output of one step.
const maxOutput = 1 << 20

// Run executes args in dir with env added to the current environment. On
// failure it returns an *Error whose diagnostics come from parse, if set.
func Run(ctx context.Context, dir string, env []string, step string, parse func(out, dir string) []Diagnostic, args ...string) error {
	if len(args) == 0 {
		return errors.New("devbuild: no command")
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out limitedBuffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e := &Error{Step: step, Output: out.String(), Err: err}
		if parse != nil {
			e.Diags = parse(e.Output, dir)
		}
		return e
	}
	return nil
}

// GoBuild compiles pkg (relative to dir, such as ".") into the binary out,
// with the build tags given.
func GoBuild(ctx context.Context, dir, pkg, out string, env []string, tags ...string) error {
	args := []string{"go", "build"}
	if len(tags) > 0 {
		args = append(args, "-tags", strings.Join(tags, ","))
	}
	return Run(ctx, dir, env, "go build", ParseGo, append(args, "-o", out, pkg)...)
}

// TemplCommand returns the command that runs templ generate in dir: the
// tool declared in go.mod, else a templ binary on PATH, else nil.
func TemplCommand(dir string) []string {
	if mod, err := os.ReadFile(filepath.Join(dir, "go.mod")); err == nil &&
		bytes.Contains(mod, []byte("github.com/a-h/templ/cmd/templ")) {
		return []string{"go", "tool", "templ", "generate"}
	}
	if p, err := exec.LookPath("templ"); err == nil {
		return []string{p, "generate"}
	}
	return nil
}

// goDiag matches "path/file.go:12:5: message" and "file.go:12: message".
var goDiag = regexp.MustCompile(`^(\S[^:]*\.(?:go|templ|s|c|h|mod|sum)):(\d+)(?::(\d+))?: (.*)$`)

// ParseGo extracts diagnostics from go build output. Lines indented by a tab
// continue the previous message; "# package" headers are skipped.
func ParseGo(out, dir string) []Diagnostic {
	var diags []Diagnostic
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), maxOutput)
	for sc.Scan() {
		line := sc.Text()
		if rest, ok := strings.CutPrefix(line, "\t"); ok {
			if n := len(diags); n > 0 {
				diags[n-1].Msg += "\n" + rest
			}
			continue
		}
		m := goDiag.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ln, err := strconv.Atoi(m[2])
		if err != nil || ln <= 0 {
			continue
		}
		col := 0
		if m[3] != "" {
			if c, err := strconv.Atoi(m[3]); err == nil {
				col = c
			}
		}
		diags = append(diags, Diagnostic{File: relPath(m[1], dir), Line: ln, Col: col, Msg: m[4]})
	}
	return diags
}

// relPath makes p relative to dir when it is inside it.
func relPath(p, dir string) string {
	native := filepath.FromSlash(p)
	if filepath.IsAbs(native) {
		if r, err := filepath.Rel(dir, native); err == nil && !strings.HasPrefix(r, "..") {
			return filepath.ToSlash(r)
		}
		return p
	}
	return filepath.ToSlash(filepath.Clean(native))
}

// Line is one source line of an excerpt.
type Line struct {
	N    int
	Text string
}

// Excerpt returns up to around lines before and after d.Line, read through
// root so that a diagnostic cannot point outside the project.
func Excerpt(root *os.Root, d Diagnostic, around int) []Line {
	if d.Line <= 0 || filepath.IsAbs(filepath.FromSlash(d.File)) {
		return nil
	}
	f, err := root.Open(filepath.FromSlash(d.File))
	if err != nil {
		return nil
	}
	defer f.Close()
	var lines []Line
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		if n < d.Line-around {
			continue
		}
		if n > d.Line+around {
			break
		}
		lines = append(lines, Line{N: n, Text: sc.Text()})
	}
	if sc.Err() != nil {
		return nil // a line too long to show, or a read error
	}
	return lines
}

// limitedBuffer keeps the first maxOutput bytes written to it.
type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := maxOutput - b.Len(); room > 0 {
		b.Buffer.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
