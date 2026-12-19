// Package checks holds the site's checks that span its code: the
// tutorial's steps and the guides' examples.
package checks

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The generated code of every tutorial step and every example is what
// tenon generate writes from its sources, as the reader's tenon dev would
// write it.
func TestGenerated(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the tenon command")
	}
	bin := filepath.Join(t.TempDir(), "tenon")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/smxgit/tenon/cmd/tenon").CombinedOutput(); err != nil {
		t.Fatalf("build tenon: %v\n%s", err, out)
	}
	steps, _ := filepath.Glob("../tutorial/step*")
	examples, _ := filepath.Glob("../examples/*/zz_tenon_gen.go")
	for _, e := range examples {
		steps = append(steps, filepath.Dir(e))
	}
	cmd := exec.Command(bin, append([]string{"generate", "--check"}, steps...)...)
	cmd.Env = os.Environ()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("tenon generate --check: %v\n%s", err, out)
	}
}
