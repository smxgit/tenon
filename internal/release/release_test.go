package release

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/project"
)

func TestEpoch(t *testing.T) {
	t.Setenv("SOURCE_DATE_EPOCH", "1700000000")
	if got := Epoch(t.TempDir()); !got.Equal(epoch) {
		t.Errorf("Epoch = %v", got)
	}
	t.Setenv("SOURCE_DATE_EPOCH", "")
	if got := Epoch(t.TempDir()); !got.Equal(time.Unix(0, 0)) {
		t.Errorf("Epoch without git = %v", got)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, b)
	}
}

func TestVersionOf(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../build/testdata/app")); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "init")
	git(t, dir, "tag", "v1.0.0")
	t.Setenv("SOURCE_DATE_EPOCH", "")
	if got := Epoch(dir); got.Unix() < 1_700_000_000 {
		t.Errorf("Epoch from git = %v", got)
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	host := project.Target{OS: "linux", Arch: "amd64"}
	r, err := build.Binary(context.Background(), p, host, filepath.Join(dir, "dist"))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := VersionOf(r.Path); err != nil || v != "v1.0.0" {
		t.Fatalf("VersionOf = %q, %v", v, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "new.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err = build.Binary(context.Background(), p, host, filepath.Join(dir, "dist")); err != nil {
		t.Fatal(err)
	}
	if _, err := VersionOf(r.Path); err == nil || !strings.Contains(err.Error(), "clean checkout") {
		t.Fatalf("dirty: %v", err)
	}
}

func fakeBins(t *testing.T, targets ...string) (*project.Project, []build.Result) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"go.mod": "module example.com/shop\n", "README.md": "# shop\n", "LICENSE": "Apache\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := project.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var bins []build.Result
	for _, s := range targets {
		tg, _ := project.ParseTarget(s)
		path := filepath.Join(dir, "dist", tg.Dir(), build.FileName("shop", tg))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("binary "+s), 0o755); err != nil {
			t.Fatal(err)
		}
		bins = append(bins, build.Result{Target: tg, Path: path, Size: 1})
	}
	return p, bins
}

func TestArchives(t *testing.T) {
	p, bins := fakeBins(t, "linux/amd64", "linux/arm/v7", "windows/amd64")
	out := filepath.Join(p.Dir, "dist")
	p.Build.Outputs.Archives = &project.Archives{Formats: []string{"tar.gz", "zip"}}
	files, err := Archives(p, bins, "1.2.0", epoch, out)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"shop_1.2.0_linux_amd64.tar.gz", "shop_1.2.0_linux_arm_v7.tar.gz", "shop_1.2.0_windows_amd64.zip"}
	var got []string
	for _, f := range files {
		got = append(got, filepath.Base(f))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("archives %q", got)
	}
	zr, err := zip.OpenReader(files[2])
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	zr.Close()
	if !slices.Equal(names, []string{"LICENSE", "README.md", "shop.exe"}) {
		t.Errorf("zip entries %q", names)
	}
	p.Build.Outputs.Archives.Formats = []string{"zip"}
	files, err = Archives(p, bins, "1.2.0", epoch, out)
	if err != nil || !strings.HasSuffix(files[0], "linux_amd64.zip") {
		t.Errorf("zip only: %q %v", files, err)
	}
	p.Build.Outputs.Archives.Formats = []string{"tar.gz"}
	files, err = Archives(p, bins, "1.2.0", epoch, out)
	if err != nil || !strings.HasSuffix(files[2], "windows_amd64.tar.gz") {
		t.Errorf("tar.gz only: %q %v", files, err)
	}
}

func TestWriteSums(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"b.zip": "B", "a.tar.gz": "A"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteSums(dir, []string{filepath.Join(dir, "b.zip"), filepath.Join(dir, "a.tar.gz")}); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	sum := func(s string) string { h := sha256.Sum256([]byte(s)); return hex.EncodeToString(h[:]) }
	if want := sum("A") + "  a.tar.gz\n" + sum("B") + "  b.zip\n"; string(b) != want {
		t.Errorf("SHA256SUMS:\n%s\nwant\n%s", b, want)
	}
}

func TestSourceOf(t *testing.T) {
	for in, want := range map[string]string{
		"github.com/smxgit/tenon":    "https://github.com/smxgit/tenon",
		"codeberg.org/a/shop/v2":     "https://codeberg.org/a/shop",
		"gitlab.com/g/sub/app/cmd/x": "https://gitlab.com/g/sub/app/cmd/x",
		"shop":                       "",
		"example.com/shop":           "https://example.com/shop",
	} {
		if got := SourceOf(in); got != want {
			t.Errorf("SourceOf(%q) = %q, want %q", in, got, want)
		}
	}
}
