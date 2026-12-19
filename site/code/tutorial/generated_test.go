// Package tutorial holds the application of the tutorial, one complete
// copy per step (step01 … step10), each compiled and tested.
package tutorial

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The generated code of every step is what tenon generate writes from
// its sources, as the reader's tenon dev would write it.
func TestGenerated(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the tenon command")
	}
	bin := filepath.Join(t.TempDir(), "tenon")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/smxgit/tenon/cmd/tenon").CombinedOutput(); err != nil {
		t.Fatalf("build tenon: %v\n%s", err, out)
	}
	steps, _ := filepath.Glob("step*")
	cmd := exec.Command(bin, append([]string{"generate", "--check"}, steps...)...)
	cmd.Env = os.Environ()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("tenon generate --check: %v\n%s", err, out)
	}
}
