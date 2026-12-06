package build

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/project"
)

// devApp writes a Tenon application that uses the local repository.
func devApp(t *testing.T) string {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/devapp\n\ngo 1.27\n\nrequire github.com/smxgit/tenon v0.0.0\n\nreplace github.com/smxgit/tenon => " + repo + "\n",
		"main.go": `package main

import "github.com/smxgit/tenon"

func main() { tenon.Run(func(a *tenon.App) error { return nil }) }
`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheckNoDevmode(t *testing.T) {
	dir := devApp(t)
	for _, c := range []struct {
		tags    []string
		wantErr bool
	}{{nil, false}, {[]string{"-tags", "tenondev"}, true}} {
		bin := filepath.Join(t.TempDir(), "app")
		args := append(append([]string{"build"}, c.tags...), "-o", bin, ".")
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build %v: %v\n%s", c.tags, err, out)
		}
		err := CheckNoDevmode(bin)
		if c.wantErr != (err != nil) || (err != nil && !strings.Contains(err.Error(), "built with the tenondev tag")) {
			t.Errorf("tags %v: err = %v", c.tags, err)
		}
	}
}

// The marker may straddle two chunks of the file.
func TestCheckNoDevmodeAcrossChunks(t *testing.T) {
	for _, at := range []int{0, chunk - 5, chunk - 1, chunk, 3*chunk - 7} {
		b := make([]byte, 4*chunk)
		copy(b[at:], marker())
		f := filepath.Join(t.TempDir(), "bin")
		if err := os.WriteFile(f, b, 0o644); err != nil {
			t.Fatal(err)
		}
		if CheckNoDevmode(f) == nil {
			t.Errorf("marker at %d not found", at)
		}
	}
}

// build.tags: [tenondev] in tenon.yaml must not give a release binary.
func TestBinaryRefusesDevmode(t *testing.T) {
	p, err := project.Load(devApp(t))
	if err != nil {
		t.Fatal(err)
	}
	p.Build.Tags = []string{"tenondev"}
	_, err = Binary(t.Context(), p, project.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, filepath.Join(t.TempDir(), "dist"))
	if err == nil || !strings.Contains(err.Error(), "built with the tenondev tag") {
		t.Errorf("err = %v", err)
	}
}

// The tenon command links this package: it must not hold the marker, or
// tenon release could not release it.
func TestTenonCommandHasNoMarker(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "tenon")
	cmd := exec.Command("go", "build", "-o", bin, "github.com/smxgit/tenon/cmd/tenon")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := CheckNoDevmode(bin); err != nil {
		t.Error(err)
	}
}
