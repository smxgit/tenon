package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const releaseYAML = `build:
  targets: [linux/amd64, linux/arm64, windows/amd64]
  outputs:
    archives:
    image: { repository: REPO, ca-certificates: none }
    dockerfile: true
`

// releaseApp is the test application in a git repository tagged v1.0.0,
// with a tenon.yaml whose image goes to repo.
func releaseApp(t *testing.T, repo string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds binaries")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../internal/build/testdata/app")); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte(strings.Replace(releaseYAML, "REPO", repo, 1)), 0o644)
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("# app\n"), 0o644)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "init"}, {"tag", "v1.0.0"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	return dir
}

// tree reads every file under dir.
func tree(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(rel)], _ = os.ReadFile(p)
		}
		return err
	})
	return out
}

func TestRelease(t *testing.T) {
	dir := releaseApp(t, "localhost:5000/app")
	var out, errb strings.Builder
	if err := run(context.Background(), []string{"release", "--dir", dir}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	first := tree(t, filepath.Join(dir, "dist"))
	for _, name := range []string{
		"app_1.0.0_linux_amd64.tar.gz", "app_1.0.0_linux_arm64.tar.gz", "app_1.0.0_windows_amd64.zip",
		"app_1.0.0_image_linux_amd64.tar", "app_1.0.0_image_linux_arm64.tar",
		"image/index.json", "image/oci-layout", "Dockerfile", "rootfs/etc/passwd", "SHA256SUMS",
		"linux_amd64/app", "windows_amd64/app.exe",
	} {
		if _, ok := first[name]; !ok {
			t.Errorf("dist/%s missing", name)
		}
		if !strings.Contains(out.String(), name) && !strings.Contains(name, "/") && name != "Dockerfile" {
			t.Errorf("output does not list %s:\n%s", name, out.String())
		}
	}
	var listed []string
	for _, line := range strings.Split(strings.TrimSpace(string(first["SHA256SUMS"])), "\n") {
		sum, name, _ := strings.Cut(line, "  ")
		h := sha256.Sum256(first[name])
		if hex.EncodeToString(h[:]) != sum {
			t.Errorf("SHA256SUMS: %s does not match", name)
		}
		listed = append(listed, name)
	}
	if len(listed) != 5 || !slices.IsSorted(listed) {
		t.Errorf("SHA256SUMS lists %q", listed)
	}
	if err := run(context.Background(), []string{"release", "--dir", dir}, &out, &errb); err != nil {
		t.Fatal(err)
	}
	second := tree(t, filepath.Join(dir, "dist"))
	if len(second) != len(first) {
		t.Errorf("second run wrote %d files, first %d", len(second), len(first))
	}
	for name, b := range first {
		if !bytes.Equal(second[name], b) {
			t.Errorf("dist/%s differs between two runs", name)
		}
	}
}

func TestReleaseRefuses(t *testing.T) {
	dir := releaseApp(t, "localhost:5000/app")
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("uncommitted"), 0o644)
	err := run(context.Background(), []string{"release", "--dir", dir}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "clean checkout") {
		t.Errorf("dirty tree: %v", err)
	}
	dir = releaseApp(t, "localhost:5000/app")
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte(strings.Replace(releaseYAML, "REPO", "x", 1)+"    packages: { formats: [deb], maintainer: m }\n"), 0o644)
	err = run(context.Background(), []string{"release", "--dir", dir}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "arrives in a later v0.6 release") {
		t.Errorf("packages: %v", err)
	}
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n"), 0o644)
	err = run(context.Background(), []string{"release", "--dir", dir}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "tenon.yaml") {
		t.Errorf("no tenon.yaml: %v", err)
	}
	dir = releaseApp(t, "localhost:5000/app")
	os.MkdirAll(filepath.Join(dir, "dist"), 0o755)
	os.WriteFile(filepath.Join(dir, "dist", "mine.txt"), []byte("keep me"), 0o644)
	err = run(context.Background(), []string{"release", "--dir", dir}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "dist") {
		t.Errorf("foreign dist: %v", err)
	}
}

func TestReleasePush(t *testing.T) {
	host := os.Getenv("TENON_TEST_REGISTRY")
	if host == "" {
		t.Skip("TENON_TEST_REGISTRY is not set")
	}
	dir := releaseApp(t, host+"/tenon-test/app")
	var out strings.Builder
	if err := run(context.Background(), []string{"release", "--dir", dir, "--push"}, &out, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), host+"/tenon-test/app:v1.0.0") {
		t.Errorf("output:\n%s", out.String())
	}
}
