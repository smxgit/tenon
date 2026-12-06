package devtest

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// listed is a package as go list -json describes it.
type listed struct {
	ImportPath   string   `json:"ImportPath"`
	Dir          string   `json:"Dir"`
	Imports      []string `json:"Imports"`
	TestImports  []string `json:"TestImports"`
	XTestImports []string `json:"XTestImports"`
}

// list runs go list -e -json on patterns in dir.
func list(ctx context.Context, dir string, patterns ...string) ([]listed, error) {
	args := append([]string{"list", "-e", "-json=ImportPath,Dir,Imports,TestImports,XTestImports"}, patterns...)
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	dec := jsontext.NewDecoder(bytes.NewReader(out))
	var pkgs []listed
	for {
		var p listed
		if err := json.UnmarshalDecode(dec, &p); err != nil {
			if errors.Is(err, io.EOF) {
				return pkgs, nil
			}
			return nil, fmt.Errorf("go list: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}

// Affected returns the packages of the main module in dir whose files
// are in changed (slash paths relative to dir) and the packages that
// import them, directly or not, in code or tests. A change to a test file
// affects its package only. all is true when every package is affected:
// go.mod, go.sum or go.work changed.
func Affected(ctx context.Context, dir string, changed []string) (pkgs []string, all bool, err error) {
	code := map[string]bool{} // directories with changed code
	tests := map[string]bool{}
	for _, c := range changed {
		switch base := path.Base(c); {
		case base == "go.mod" || base == "go.sum" || base == "go.work":
			return nil, true, nil
		case strings.HasSuffix(base, "_test.go"):
			tests[path.Dir(c)] = true
		case strings.HasSuffix(base, ".go") || strings.HasSuffix(base, ".templ"):
			code[path.Dir(c)] = true
		}
	}
	if len(code) == 0 && len(tests) == 0 {
		return nil, false, nil
	}
	ls, err := list(ctx, dir, "./...")
	if err != nil {
		return nil, false, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, false, err
	}
	rel := func(p listed) string {
		r, err := filepath.Rel(abs, p.Dir)
		if err != nil {
			return ""
		}
		return filepath.ToSlash(r)
	}
	hit := map[string]bool{} // packages whose code changed, and their importers
	result := map[string]bool{}
	for _, p := range ls {
		if code[rel(p)] {
			hit[p.ImportPath] = true
		}
		if tests[rel(p)] {
			result[p.ImportPath] = true
		}
	}
	for grew := true; grew; {
		grew = false
		for _, p := range ls {
			if !hit[p.ImportPath] && slices.ContainsFunc(p.Imports, func(i string) bool { return hit[i] }) {
				hit[p.ImportPath], grew = true, true
			}
		}
	}
	for _, p := range ls {
		in := func(i string) bool { return hit[i] }
		if hit[p.ImportPath] || slices.ContainsFunc(p.TestImports, in) || slices.ContainsFunc(p.XTestImports, in) {
			result[p.ImportPath] = true
		}
	}
	for p := range result {
		pkgs = append(pkgs, p)
	}
	slices.Sort(pkgs)
	return pkgs, false, nil
}

// RunOptions describe a run of go test.
type RunOptions struct {
	Dir  string   // the module directory
	Pkgs []string // import paths; nil means ./...
	Race bool
	Env  []string // nil means the environment of tenon dev
	// Profile, if set, is the file go test writes the coverage profile
	// to; Result.Profile is read from it.
	Profile string
}

// Run runs go test -json and reads its result. Failing tests are not an
// error. Canceling ctx kills go test and the test binaries it started,
// and returns a Result with Canceled set.
func Run(ctx context.Context, o RunOptions) (Result, error) {
	start := time.Now()
	pkgs := o.Pkgs
	if len(pkgs) == 0 {
		pkgs = []string{"./..."}
	}
	args := []string{"test", "-json", "-cover"}
	if o.Race {
		args = append(args, "-race")
	}
	if o.Profile != "" {
		args = append(args, "-coverprofile="+o.Profile)
	}
	cmd := exec.CommandContext(ctx, "go", append(args, pkgs...)...)
	cmd.Dir, cmd.Env = o.Dir, o.Env
	killGroup(cmd)
	cmd.WaitDelay = 2 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return Result{}, err
	}
	if err := cmd.Start(); err != nil {
		return Result{}, err
	}
	r, perr := Parse(out)
	werr := cmd.Wait()
	r.Took = time.Since(start)
	if ctx.Err() != nil {
		return Result{Canceled: true, Took: r.Took}, nil
	}
	if perr != nil {
		return Result{}, perr
	}
	if werr != nil && len(r.Packages) == 0 {
		return Result{}, fmt.Errorf("go test: %v: %s", werr, strings.TrimSpace(stderr.String()))
	}
	if o.Profile != "" {
		if f, err := os.Open(o.Profile); err == nil {
			r.Profile, _ = ParseProfile(f) // no profile when no package built
			f.Close()
		}
	}
	if ls, err := list(ctx, o.Dir, pkgs...); err == nil {
		dirs := map[string]string{}
		for _, p := range ls {
			dirs[p.ImportPath] = p.Dir
		}
		for i := range r.Packages {
			r.Packages[i].Dir = dirs[r.Packages[i].Path]
		}
	}
	return r, nil
}

// TestEnv is env without the variables tests must not see: those tenon
// dev gives the application only.
func TestEnv(env []string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "TENON_DEV_SOCKET", "TENON_SERVER_ADDR", "TENON_MANAGEMENT_ADDR", "TENON_EDITOR":
			continue
		}
		out = append(out, kv)
	}
	return out
}
