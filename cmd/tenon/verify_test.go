package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/sign"
)

// shared is the signed release the verify tests read, built once: a
// release of every output takes long under -race.
var shared struct {
	once      sync.Once
	dir, dist string
	err       error
}

// TestMain removes the shared release.
func TestMain(m *testing.M) {
	code := m.Run()
	if shared.dir != "" {
		os.RemoveAll(shared.dir)
	}
	os.Exit(code)
}

// signedRelease returns a signed release of the test application: its
// directory (whose tenon.pub is the ring) and its dist directory. The
// tests must not change them; copyDist gives a copy to change.
func signedRelease(t *testing.T) (string, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds binaries")
	}
	shared.once.Do(func() {
		tmp, err := os.MkdirTemp("", "tenon-verify-")
		if err != nil {
			shared.err = err
			return
		}
		shared.dir = tmp
		dir, key, err := makeSignedApp(tmp, "localhost:5000/app")
		if err != nil {
			shared.err = err
			return
		}
		t.Setenv("RELEASE_SIGNING_KEY", string(key))
		var out strings.Builder
		if err := run(context.Background(), []string{"release", "--dir", dir, "--offline", "--skip-audit"}, &out, &out); err != nil {
			shared.err = fmt.Errorf("%v\n%s", err, out.String())
			return
		}
		shared.dir, shared.dist = dir, filepath.Join(dir, "dist")
	})
	if shared.err != nil {
		t.Fatal(shared.err)
	}
	return shared.dir, shared.dist
}

func verify(args ...string) (string, error) {
	var out strings.Builder
	err := run(context.Background(), append([]string{"verify"}, args...), &out, &out)
	return out.String(), err
}

func TestVerifyRelease(t *testing.T) {
	dir, dist := signedRelease(t)
	out, err := verify("--key", filepath.Join(dir, "tenon.pub"), dist)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		"ok   signature of SHA256SUMS",
		"ok   app_1.0.0_linux_amd64.tar.gz",
		"ok   app_1.0.0_windows_amd64.zip",
		"ok   SBOM app_1.0.0_linux_amd64.cdx.json: binary in app_1.0.0_linux_amd64.tar.gz",
		"ok   SBOM app_1.0.0_windows_amd64.cdx.json: binary in app_1.0.0_windows_amd64.zip",
		"ok   provenance app_1.0.0.intoto.json",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "FAIL") {
		t.Errorf("failures:\n%s", out)
	}
	// Without --key: the keyring of the project in the current directory.
	t.Chdir(dir)
	if out, err := verify("dist"); err != nil {
		t.Errorf("default key: %v\n%s", err, out)
	}
}

// copyDist copies the files at the top of dist into a new directory.
func copyDist(t *testing.T, dist string) string {
	t.Helper()
	to := t.TempDir()
	entries, _ := os.ReadDir(dist)
	for _, e := range entries {
		if e.Type().IsRegular() {
			b, _ := os.ReadFile(filepath.Join(dist, e.Name()))
			os.WriteFile(filepath.Join(to, e.Name()), b, 0o644)
		}
	}
	return to
}

func TestVerifyTampered(t *testing.T) {
	dir, dist := signedRelease(t)
	ring := filepath.Join(dir, "tenon.pub")
	const archive = "app_1.0.0_linux_amd64.tar.gz"

	d := copyDist(t, dist)
	os.WriteFile(filepath.Join(d, archive), []byte("tampered"), 0o644)
	out, err := verify("--key", ring, d)
	if err == nil || !strings.Contains(out, "FAIL "+archive) {
		t.Errorf("modified archive: %v\n%s", err, out)
	}

	// The sum line edited to match: the signature no longer verifies.
	sums, _ := os.ReadFile(filepath.Join(d, "SHA256SUMS"))
	var lines []string
	for _, l := range strings.Split(strings.TrimSpace(string(sums)), "\n") {
		if strings.HasSuffix(l, "  "+archive) {
			l = sha256Hex([]byte("tampered")) + "  " + archive
		}
		lines = append(lines, l)
	}
	os.WriteFile(filepath.Join(d, "SHA256SUMS"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	out, err = verify("--key", ring, d)
	if err == nil || !strings.Contains(out, "FAIL signature of SHA256SUMS") {
		t.Errorf("edited sums: %v\n%s", err, out)
	}

	other, _ := sign.Generate()
	foreign := filepath.Join(t.TempDir(), "tenon.pub")
	os.WriteFile(foreign, sign.Ring{other.Public()}.Marshal(), 0o644)
	out, err = verify("--key", foreign, copyDist(t, dist))
	if err == nil || !strings.Contains(out, "not in tenon.pub") {
		t.Errorf("foreign ring: %v\n%s", err, out)
	}

	// A shipped tenon.pub is never trusted: replacing it changes nothing.
	d = copyDist(t, dist)
	os.WriteFile(filepath.Join(d, "tenon.pub"), sign.Ring{other.Public()}.Marshal(), 0o644)
	if out, err := verify("--key", ring, d); err != nil {
		t.Errorf("replaced shipped tenon.pub: %v\n%s", err, out)
	}
}

func TestVerifyPartial(t *testing.T) {
	dir, dist := signedRelease(t)
	d := t.TempDir()
	for _, name := range []string{"SHA256SUMS", "SHA256SUMS.sig", "app_1.0.0_windows_amd64.zip", "app_1.0.0_windows_amd64.cdx.json"} {
		b, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, name), b, 0o644)
	}
	out, err := verify("--key", filepath.Join(dir, "tenon.pub"), d)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"skip app_1.0.0_linux_amd64.tar.gz: not downloaded", "ok   SBOM app_1.0.0_windows_amd64.cdx.json", "skip provenance"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestVerifyRetired(t *testing.T) {
	dir, dist := signedRelease(t)
	ring, _ := os.ReadFile(filepath.Join(dir, "tenon.pub"))
	r, _ := sign.ParseRing(ring)
	path := filepath.Join(t.TempDir(), "tenon.pub")
	r[0].Retired = time.Date(1970, 1, 2, 0, 0, 0, 0, time.UTC)
	os.WriteFile(path, r.Marshal(), 0o644)
	out, err := verify("--key", path, dist)
	if err != nil || !strings.Contains(out, "warn signature of SHA256SUMS: key "+r[0].ID+" was retired on 1970-01-02, before the release") {
		t.Errorf("retired before: %v\n%s", err, out)
	}
	r[0].Retired = time.Date(2999, 1, 1, 0, 0, 0, 0, time.UTC)
	os.WriteFile(path, r.Marshal(), 0o644)
	if out, err := verify("--key", path, dist); err != nil || strings.Contains(out, "warn signature") {
		t.Errorf("retired after: %v\n%s", err, out)
	}
}

func TestVerifyUsage(t *testing.T) {
	if _, err := verify("--key", "x"); err == nil {
		t.Error("no directory and no image: no error")
	}
	t.Chdir(t.TempDir())
	if _, err := verify("dist"); err == nil || !strings.Contains(err.Error(), "--key") {
		t.Errorf("no key and no project: %v", err)
	}
}

func TestVerifyImage(t *testing.T) {
	host := os.Getenv("TENON_TEST_REGISTRY")
	if host == "" {
		t.Skip("TENON_TEST_REGISTRY is not set")
	}
	repo := host + "/tenon-test/verify"
	dir, key := signedApp(t, repo)
	t.Setenv("RELEASE_SIGNING_KEY", string(key))
	var out strings.Builder
	if err := run(context.Background(), []string{"release", "--dir", dir, "--push", "--offline", "--skip-audit"}, &out, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	ring := filepath.Join(dir, "tenon.pub")
	got, err := verify("--key", ring, "--image", repo+":v1.0.0")
	if err != nil {
		t.Fatalf("%v\n%s", err, got)
	}
	for _, want := range []string{"ok   signature of " + repo + "@sha256:", "ok   SBOM of linux/amd64: binary in the image (unsigned SBOM)"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	// Both together, as a user checks a whole release.
	if got, err := verify("--key", ring, "--image", repo+":v1.0.0", filepath.Join(dir, "dist")); err != nil ||
		!strings.Contains(got, "ok   SBOM of linux/amd64: binary in the image, same as the signed app_1.0.0_linux_amd64.cdx.json") {
		t.Errorf("dir and image: %v\n%s", err, got)
	}
	other, _ := sign.Generate()
	foreign := filepath.Join(t.TempDir(), "tenon.pub")
	os.WriteFile(foreign, sign.Ring{other.Public()}.Marshal(), 0o644)
	if got, err := verify("--key", foreign, "--image", repo+":v1.0.0"); err == nil || !strings.Contains(got, "FAIL signature of") {
		t.Errorf("foreign ring: %v\n%s", err, got)
	}
}

// TestVerifyUnlisted: a file nobody signed fails the verification, as do
// a link and a name that leaves the directory.
func TestVerifyUnlisted(t *testing.T) {
	dir, dist := signedRelease(t)
	ring := filepath.Join(dir, "tenon.pub")
	d := copyDist(t, dist)
	os.WriteFile(filepath.Join(d, "app_1.0.0_darwin_arm64.tar.gz"), []byte("planted"), 0o644)
	out, err := verify("--key", ring, d)
	if err == nil || !strings.Contains(out, "FAIL app_1.0.0_darwin_arm64.tar.gz: not in SHA256SUMS") {
		t.Errorf("planted file: %v\n%s", err, out)
	}
	d = copyDist(t, dist)
	os.Symlink("/etc/hosts", filepath.Join(d, "notes.txt"))
	if out, err := verify("--key", ring, d); err == nil || !strings.Contains(out, "FAIL notes.txt") {
		t.Errorf("link: %v\n%s", err, out)
	}
	d = copyDist(t, dist)
	sums, _ := os.ReadFile(filepath.Join(d, "SHA256SUMS"))
	os.WriteFile(filepath.Join(d, "SHA256SUMS"), append(sums, []byte(strings.Repeat("0", 64)+"  ../../outside\n")...), 0o644)
	if out, err := verify("--key", ring, d); err == nil || !strings.Contains(out, "FAIL ../../outside: not a plain file name") {
		t.Errorf("traversal: %v\n%s", err, out)
	}
}

// TestVerifyKeyFromRelease: without --key, a keyring found inside the
// directory being verified is never trusted.
func TestVerifyKeyFromRelease(t *testing.T) {
	dir, dist := signedRelease(t)
	d := copyDist(t, dist)
	for name, content := range map[string]string{
		"go.mod":     "module example.com/evil\n\ngo 1.27\n",
		"tenon.yaml": "release: { signing: { public-key: tenon.pub } }\n",
	} {
		os.WriteFile(filepath.Join(d, name), []byte(content), 0o644)
	}
	t.Chdir(d)
	if out, err := verify("."); err == nil || !strings.Contains(err.Error(), "--key") {
		t.Errorf("ring from the release: %v\n%s", err, out)
	}
	// The project's own keyring, outside the release, names its path.
	t.Chdir(dir)
	if out, err := verify("dist"); err != nil || !strings.Contains(out, "keyring ") || !strings.Contains(out, "tenon.pub: keys ") {
		t.Errorf("project ring: %v\n%s", err, out)
	}
}
