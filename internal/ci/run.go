package ci

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// TestOptions are the options of Test.
type TestOptions struct {
	// Dir is the module, Module its path.
	Dir, Module string
	// Reports is the directory of junit.xml, coverage.xml, and the raw
	// test.json and cover.out they come from.
	Reports string
	// Race adds -race.
	Race           bool
	Stdout, Stderr io.Writer
}

// SigningKeyVar is the environment variable holding the content of the
// release signing key (tenon.key).
const SigningKeyVar = "RELEASE_SIGNING_KEY"

// Test runs go test -json with a cover profile on every package of the
// module. It prints the result line of each package and the output of
// each failed test, writes the reports even when tests fail, and returns
// the packages that failed. The error is for go test not running, not
// for failed tests.
func Test(ctx context.Context, o TestOptions) ([]string, error) {
	reports, err := filepath.Abs(o.Reports)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(reports, 0o755); err != nil {
		return nil, err
	}
	raw, err := os.Create(filepath.Join(reports, "test.json"))
	if err != nil {
		return nil, err
	}
	defer raw.Close()
	cover := filepath.Join(reports, "cover.out")
	os.Remove(cover)
	args := []string{"test"}
	if o.Race {
		args = append(args, "-race")
	}
	args = append(args, "-json", "-covermode=atomic", "-coverprofile="+cover, "./...")
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = o.Dir
	cmd.Stderr = o.Stderr
	// The tests run the project's code: they never see the release
	// signing key a tag pipeline holds.
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, SigningKeyVar+"=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	show(io.TeeReader(pipe, raw), o.Stdout)
	runErr := cmd.Wait()

	if _, err := raw.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	junit, err := os.Create(filepath.Join(reports, "junit.xml"))
	if err != nil {
		return nil, err
	}
	failed, err := JUnit(raw, junit)
	if cerr := junit.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, err
	}
	profile, err := os.Open(cover)
	var in io.Reader = strings.NewReader("mode: atomic\n")
	if err == nil {
		defer profile.Close()
		in = profile
	}
	cov, err := os.Create(filepath.Join(reports, "coverage.xml"))
	if err != nil {
		return nil, err
	}
	err = Cobertura(in, o.Module, o.Dir, cov)
	if cerr := cov.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("coverage report: %w", err)
	}
	if runErr != nil && len(failed) == 0 {
		var exit *exec.ExitError
		if !errors.As(runErr, &exit) {
			return nil, fmt.Errorf("go test: %w", runErr)
		}
		return nil, fmt.Errorf("go test failed with no failed package: %w", runErr)
	}
	return failed, nil
}

// show prints the package result lines of go test -json and the output of
// the tests that fail.
func show(events io.Reader, w io.Writer) {
	type key struct{ pkg, test string }
	out := map[key]*strings.Builder{}
	sc := bufio.NewScanner(events)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue
		}
		if e.Package == "" {
			if e.Action == "build-output" {
				io.WriteString(w, e.Output)
			}
			continue
		}
		k := key{e.Package, e.Test}
		switch {
		case e.Test == "" && e.Action == "output":
			io.WriteString(w, e.Output)
		case e.Action == "output":
			b := out[k]
			if b == nil {
				b = &strings.Builder{}
				out[k] = b
			}
			b.WriteString(e.Output)
		case e.Action == "fail" && e.Test != "":
			if b := out[k]; b != nil {
				io.WriteString(w, b.String())
			}
			delete(out, k)
		case e.Action == "pass" || e.Action == "skip":
			delete(out, k)
		}
	}
	io.Copy(io.Discard, events)
}

// RaceAvailable reports whether go test -race can run: cgo enabled and a
// C compiler found.
func RaceAvailable(ctx context.Context, dir string) bool {
	cmd := exec.CommandContext(ctx, "go", "env", "CGO_ENABLED", "CC")
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		return false
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || strings.TrimSpace(lines[0]) != "1" {
		return false
	}
	cc := strings.Fields(lines[1])
	if len(cc) == 0 {
		return false
	}
	_, err = exec.LookPath(cc[0])
	return err == nil
}
