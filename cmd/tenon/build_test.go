package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// buildApp copies the test application of internal/build and runs
// tenon build in it with args; files are added to the copy first.
func buildApp(t *testing.T, files map[string]string, args ...string) (dir, stdout string, err error) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds binaries")
	}
	dir = t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../internal/build/testdata/app")); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var out, errb strings.Builder
	err = run(context.Background(), append([]string{"build", "--dir", dir}, args...), &out, &errb)
	return dir, out.String(), err
}

func TestBuildDefaults(t *testing.T) {
	dir, out, err := buildApp(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join("dist", runtime.GOOS+"_"+runtime.GOARCH, "app")
	if runtime.GOOS == "windows" {
		rel += ".exe"
	}
	if !strings.Contains(out, rel) || !strings.Contains(out, " MB") {
		t.Errorf("stdout = %q, want %s and its size", out, rel)
	}
	if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
		t.Error(err)
	}
}

func TestBuildTarget(t *testing.T) {
	dir, _, err := buildApp(t, nil, "--target", "linux/arm/v7")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "dist", "linux_arm_v7", "app")); err != nil {
		t.Error(err)
	}
}

func TestBuildBudget(t *testing.T) {
	_, _, err := buildApp(t, map[string]string{"tenon.yaml": "build:\n  max-size: 1KB\n"})
	if err == nil || !strings.Contains(err.Error(), "> 1.0 KB") || !strings.Contains(err.Error(), "app") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildCompileError(t *testing.T) {
	_, _, err := buildApp(t, map[string]string{"main.go": "package main\n\nfunc main() {\n"})
	if err == nil || !strings.Contains(err.Error(), "main.go:") || strings.Contains(err.Error(), "goroutine") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildSizeReport(t *testing.T) {
	_, out, err := buildApp(t, nil, "--size-report")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "runtime") || !strings.Contains(out, "total") {
		t.Errorf("stdout = %q", out)
	}
}
