package ci

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// TestTestHidesSigningKey: the tests of a tag pipeline never see the
// release signing key.
func TestTestHidesSigningKey(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test")
	}
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":     "module example.com/k\n\ngo 1.27\n",
		"k_test.go":  "package k\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestKey(t *testing.T) {\n\tif os.Getenv(\"RELEASE_SIGNING_KEY\") != \"\" {\n\t\tt.Fatal(\"the signing key is visible\")\n\t}\n}\n",
	} {
		os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644)
	}
	t.Setenv("RELEASE_SIGNING_KEY", "tenon-signing-key v1")
	failed, err := Test(context.Background(), TestOptions{Dir: dir, Module: "example.com/k", Reports: filepath.Join(dir, "reports"), Stdout: io.Discard, Stderr: io.Discard})
	if err != nil || len(failed) != 0 {
		t.Errorf("failed %v, %v", failed, err)
	}
}
