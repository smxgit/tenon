package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/oci"
	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/sign"
)

const releaseYAML = `release: { url: "https://example.com/dl/{{version}}" }
build:
  targets: [linux/amd64, linux/arm64, darwin/arm64, windows/amd64]
  outputs:
    archives:
    image: { repository: REPO, ca-certificates: none }
    dockerfile: true
    packages: { maintainer: "T <t@example.com>", license: MIT }
    installers: [homebrew, scoop, winget]
    deploy: [kustomize, helm, compose, systemd, launchd]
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
	dir, err := makeReleaseApp(t.TempDir(), repo)
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// makeReleaseApp writes releaseApp's application into dir.
func makeReleaseApp(dir, repo string) (string, error) {
	if err := os.CopyFS(dir, os.DirFS("../../internal/build/testdata/app")); err != nil {
		return "", err
	}
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte(strings.Replace(releaseYAML, "REPO", repo, 1)), 0o644)
	os.WriteFile(filepath.Join(dir, "README.md"), []byte("# app\n"), 0o644)
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "init"}, {"tag", "v1.0.0"}} {
		if err := git(dir, args...); err != nil {
			return "", err
		}
	}
	return dir, nil
}

func git(dir string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
	cmd.Dir = dir
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %v: %v %s", args, err, b)
	}
	return nil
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
	if err := run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	first := tree(t, filepath.Join(dir, "dist"))
	for _, name := range []string{
		"app_1.0.0_linux_amd64.tar.gz", "app_1.0.0_linux_arm64.tar.gz", "app_1.0.0_windows_amd64.zip",
		"app_1.0.0_image_linux_amd64.tar", "app_1.0.0_image_linux_arm64.tar",
		"image/index.json", "image/oci-layout", "Dockerfile", "rootfs/etc/passwd", "SHA256SUMS",
		"linux_amd64/app", "windows_amd64/app.exe",
		"app_1.0.0_amd64.deb", "app-1.0.0-1.aarch64.rpm", "app-1.0.0-r0.x86_64.apk",
		"installers/homebrew/app.rb", "installers/scoop/app.json", "deploy/helm/app/Chart.yaml",
		"deploy/kustomize/base/deployment.yaml", "deploy/compose.yaml", "deploy/systemd/app.service",
		"app_1.0.0_installers.tar.gz", "app_1.0.0_deploy.tar.gz",
		"app_1.0.0_linux_amd64.cdx.json", "app_1.0.0_linux_arm64.spdx.json", "app_1.0.0_darwin_arm64.cdx.json",
		"app_1.0.0_windows_amd64.spdx.json", "app_1.0.0.intoto.json",
	} {
		if _, ok := first[name]; !ok {
			t.Errorf("dist/%s missing", name)
		}
		if !strings.Contains(out.String(), name) && !strings.Contains(name, "/") && name != "Dockerfile" {
			t.Errorf("output does not list %s:\n%s", name, out.String())
		}
	}
	if rb := string(first["installers/homebrew/app.rb"]); !strings.Contains(rb, "https://example.com/dl/v1.0.0/app_1.0.0_darwin_arm64.tar.gz") {
		t.Errorf("formula:\n%s", rb)
	}
	if dep := string(first["deploy/kustomize/base/deployment.yaml"]); !strings.Contains(dep, "image: localhost:5000/app:v1.0.0") {
		t.Errorf("deployment:\n%s", dep)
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
	// 4 archives, 2 image tars, 2 linux targets × 3 package formats, 2
	// manifest bundles, 4 targets × 2 SBOMs, the provenance.
	if len(listed) != 23 || !slices.IsSorted(listed) {
		t.Errorf("SHA256SUMS lists %q", listed)
	}
	var cdx struct {
		Metadata struct {
			Component struct {
				Hashes []struct {
					Content string `json:"content"`
				} `json:"hashes"`
				Properties []struct {
					Name  string `json:"name"`
					Value string `json:"value"`
				} `json:"properties"`
			} `json:"component"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(first["app_1.0.0_linux_arm64.cdx.json"], &cdx); err != nil {
		t.Fatal(err)
	}
	binSum := sha256.Sum256(first["linux_arm64/app"])
	if c := cdx.Metadata.Component; len(c.Hashes) != 1 || c.Hashes[0].Content != hex.EncodeToString(binSum[:]) ||
		!slices.ContainsFunc(c.Properties, func(p struct {
			Name  string `json:"name"`
			Value string `json:"value"`
		}) bool {
			return p.Name == "tenon:archive" && p.Value == "app_1.0.0_linux_arm64.tar.gz"
		}) {
		t.Errorf("linux/arm64 SBOM component %+v", c)
	}
	var prov struct {
		Subject []struct {
			Name string `json:"name"`
		} `json:"subject"`
		Predicate struct {
			RunDetails struct {
				Builder struct {
					ID string `json:"id"`
				} `json:"builder"`
			} `json:"runDetails"`
		} `json:"predicate"`
	}
	if err := json.Unmarshal(first["app_1.0.0.intoto.json"], &prov); err != nil {
		t.Fatal(err)
	}
	if len(prov.Subject) != 22 || prov.Predicate.RunDetails.Builder.ID != "https://github.com/smxgit/tenon/local" {
		t.Errorf("provenance: %d subjects, builder %s", len(prov.Subject), prov.Predicate.RunDetails.Builder.ID)
	}
	if err := run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &out, &errb); err != nil {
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
	err := run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "clean checkout") {
		t.Errorf("dirty tree: %v", err)
	}
	dir = releaseApp(t, "localhost:5000/app")
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte(strings.Replace(strings.Replace(releaseYAML, "REPO", "x", 1), "release:", "x-release:", 1)), 0o644)
	err = run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), `"x-release"`) {
		t.Errorf("unknown key: %v", err)
	}
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte("build:\n  targets: [darwin/arm64]\n  outputs:\n    packages: { maintainer: m }\n"), 0o644)
	err = run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "no linux target") {
		t.Errorf("packages without a linux target: %v", err)
	}
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n"), 0o644)
	err = run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "tenon.yaml") {
		t.Errorf("no tenon.yaml: %v", err)
	}
	dir = releaseApp(t, "localhost:5000/app")
	os.MkdirAll(filepath.Join(dir, "dist"), 0o755)
	os.WriteFile(filepath.Join(dir, "dist", "mine.txt"), []byte("keep me"), 0o644)
	err = run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "dist") {
		t.Errorf("foreign dist: %v", err)
	}
}

func TestReleasePush(t *testing.T) {
	host := os.Getenv("TENON_TEST_REGISTRY")
	if host == "" {
		t.Skip("TENON_TEST_REGISTRY is not set")
	}
	dir, key := signedApp(t, host+"/tenon-test/app")
	t.Setenv("RELEASE_SIGNING_KEY", string(key))
	var out strings.Builder
	if err := run(context.Background(), []string{"release", "--dir", dir, "--push", "--offline"}, &out, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), host+"/tenon-test/app:v1.0.0") || !strings.Contains(out.String(), "pushed sbom linux/amd64") ||
		!strings.Contains(out.String(), "pushed signature "+host+"/tenon-test/app@sha256:") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestWritePackagesSkipsApkPseudoVersion(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "app")
	os.WriteFile(bin, []byte("binary"), 0o755)
	p := &project.Project{Dir: dir, Name: "app"}
	p.Build.Outputs.Packages = &project.Packages{Formats: []string{"deb", "rpm", "apk"}, Maintainer: "m", Description: "app"}
	var stderr strings.Builder
	paths, err := writePackages(p, []build.Result{{Target: project.Target{OS: "linux", Arch: "amd64"}, Path: bin}},
		"v0.0.0-20261206083212-5c8df07a0dc8", time.Unix(0, 0), dir, &stderr)
	if err != nil || len(paths) != 2 || !strings.Contains(stderr.String(), "apk") {
		t.Errorf("paths %q, err %v, stderr %q", paths, err, stderr.String())
	}
}

// retag commits the changes of the test application and moves v1.0.0.
func retag(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{{"commit", "-qam", "change"}, {"tag", "-f", "v1.0.0"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
}

func TestReleaseURLFlag(t *testing.T) {
	dir := releaseApp(t, "localhost:5000/app")
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte("build:\n  targets: [darwin/arm64]\n  outputs:\n    archives:\n    installers: [homebrew]\n"), 0o644)
	retag(t, dir)
	err := run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "installers need release.url") {
		t.Fatalf("no release.url: %v", err)
	}
	if err := run(context.Background(), []string{"release", "--dir", dir, "--offline", "--release-url", "https://dl.example.com/{{version}}"}, &strings.Builder{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	rb, _ := os.ReadFile(filepath.Join(dir, "dist/installers/homebrew/app.rb"))
	if !strings.Contains(string(rb), "https://dl.example.com/v1.0.0/app_1.0.0_darwin_arm64.tar.gz") {
		t.Errorf("formula:\n%s", rb)
	}
}

// TestReleaseImageSecret: a secret compiled into the binary stops the
// release before the image leaves the machine.
func TestReleaseImageSecret(t *testing.T) {
	dir := releaseApp(t, "registry.example.com/acme/app")
	token := "ghp" + "_" + strings.Repeat("Zx", 18)
	main := "package main\n\nimport \"fmt\"\n\nvar key = \"" + token + "\"\n\nfunc main() { fmt.Println(key) }\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(main), 0o644); err != nil {
		t.Fatal(err)
	}
	retag(t, dir)
	var out strings.Builder
	err := run(context.Background(), []string{"release", "--dir", dir, "--skip-audit"}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "GitHub token") || !strings.Contains(err.Error(), "image") {
		t.Fatalf("err %v\n%s", err, out.String())
	}
	if strings.Contains(err.Error(), token) {
		t.Error("the error shows the secret")
	}
	if !strings.Contains(out.String(), "audit skipped: --skip-audit") {
		t.Errorf("the skipped audit is not printed:\n%s", out.String())
	}
}

// TestReleaseRunsAudit: tenon release audits first.
func TestReleaseRunsAudit(t *testing.T) {
	dir := releaseApp(t, "registry.example.com/acme/app")
	bad := "package main\n\nimport \"crypto/tls\"\n\nfunc main() { _ = &tls.Config{InsecureSkipVerify: true} }\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	retag(t, dir)
	var out strings.Builder
	err := run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &out, &out)
	if err == nil || !strings.Contains(out.String(), "tls-insecure") {
		t.Fatalf("err %v\n%s", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "dist", "SHA256SUMS")); err == nil {
		t.Error("released despite the audit")
	}
}

// TestReleaseNoArchives: without archives, each target still has its
// SBOMs, which name no archive.
func TestReleaseNoArchives(t *testing.T) {
	dir := releaseApp(t, "x")
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte("build:\n  targets: [linux/amd64]\n  outputs:\n    packages: { maintainer: m }\n"), 0o644)
	retag(t, dir)
	var out, errb strings.Builder
	if err := run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	for _, name := range []string{"app_1.0.0_linux_amd64.cdx.json", "app_1.0.0_linux_amd64.spdx.json", "app_1.0.0.intoto.json"} {
		b, err := os.ReadFile(filepath.Join(dir, "dist", name))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "tenon:archive") {
			t.Errorf("%s names an archive", name)
		}
	}
}

// signedYAML is a signed release with a tar.gz, a zip and an image: what
// signing and verify need, quicker to build than releaseYAML.
const signedYAML = `release: { signing: { public-key: tenon.pub } }
build:
  targets: [linux/amd64, windows/amd64]
  outputs:
    archives:
    image: { repository: REPO, ca-certificates: none }
`

// signedApp is releaseApp with a keyring committed and signing on; it
// returns the directory and the private key's text.
func signedApp(t *testing.T, repo string) (string, []byte) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds binaries")
	}
	dir, key, err := makeSignedApp(t.TempDir(), repo)
	if err != nil {
		t.Fatal(err)
	}
	return dir, key
}

// makeSignedApp writes signedApp's application into dir.
func makeSignedApp(dir, repo string) (string, []byte, error) {
	dir, err := makeReleaseApp(dir, repo)
	if err != nil {
		return "", nil, err
	}
	k, err := sign.Generate()
	if err != nil {
		return "", nil, err
	}
	os.WriteFile(filepath.Join(dir, "tenon.pub"), sign.Ring{k.Public()}.Marshal(), 0o644)
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte(strings.Replace(signedYAML, "REPO", repo, 1)), 0o644)
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-qm", "signing"}, {"tag", "-f", "v1.0.0"}} {
		if err := git(dir, args...); err != nil {
			return "", nil, err
		}
	}
	return dir, k.Marshal(), nil
}

func TestReleaseSigned(t *testing.T) {
	dir, key := signedApp(t, "localhost:5000/app")
	// A CI secret with CRLF line ends.
	t.Setenv("RELEASE_SIGNING_KEY", strings.ReplaceAll(string(key), "\n", "\r\n"))
	var out, errb strings.Builder
	if err := run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	dist := filepath.Join(dir, "dist")
	if m, _ := filepath.Glob(filepath.Join(dist, "*.vulns")); len(m) > 0 || !strings.Contains(out.String(), "skipped the .vulns summaries (--offline)") {
		t.Errorf("offline release: summaries %v, output:\n%s", m, out.String())
	}
	sums, _ := os.ReadFile(filepath.Join(dist, "SHA256SUMS"))
	sigb, err := os.ReadFile(filepath.Join(dist, "SHA256SUMS.sig"))
	if err != nil {
		t.Fatal(err)
	}
	var sig sign.Signature
	if err := json.Unmarshal(sigb, &sig); err != nil {
		t.Fatal(err)
	}
	pub, _ := os.ReadFile(filepath.Join(dir, "tenon.pub"))
	ring, _ := sign.ParseRing(pub)
	if _, err := ring.Verify(sign.ContextSums, sums, sig); err != nil {
		t.Errorf("SHA256SUMS.sig: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dist, "tenon.pub")); !bytes.Equal(b, pub) {
		t.Error("dist/tenon.pub missing or different")
	}
	if os.Getenv("RELEASE_SIGNING_KEY") != "" {
		t.Error("the release left RELEASE_SIGNING_KEY in the environment of its subprocesses")
	}
	if strings.Contains(string(sums), "SHA256SUMS.sig") || strings.Contains(string(sums), "tenon.pub") {
		t.Errorf("SHA256SUMS lists the signature or the keyring:\n%s", sums)
	}
	if !strings.Contains(out.String(), "SHA256SUMS.sig") {
		t.Errorf("output:\n%s", out.String())
	}
	// The image index is signed for its repository.
	var layout struct {
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	lb, _ := os.ReadFile(filepath.Join(dist, "image/index.json"))
	if err := json.Unmarshal(lb, &layout); err != nil || len(layout.Manifests) != 1 {
		t.Fatalf("image/index.json: %v %s", err, lb)
	}
	ib, err := os.ReadFile(filepath.Join(dist, "app_1.0.0_image.sig"))
	if err != nil {
		t.Fatal(err)
	}
	var isig sign.Signature
	if err := json.Unmarshal(ib, &isig); err != nil {
		t.Fatal(err)
	}
	if want := "tenon-image-signature v1\nlocalhost:5000/app@" + layout.Manifests[0].Digest + "\n"; isig.Payload != want {
		t.Errorf("payload %q, want %q", isig.Payload, want)
	}
	if _, err := ring.Verify(sign.ContextImage, []byte(isig.Payload), isig); err != nil {
		t.Errorf("image signature: %v", err)
	}
	if strings.Contains(string(sums), "_image.sig") {
		t.Error("SHA256SUMS lists the image signature")
	}
}

func TestReleaseSigningRefuses(t *testing.T) {
	dir, key := signedApp(t, "localhost:5000/app")
	t.Setenv("RELEASE_SIGNING_KEY", "")
	release := func() error {
		return run(context.Background(), []string{"release", "--dir", dir, "--offline", "--skip-audit"}, &strings.Builder{}, &strings.Builder{})
	}
	if err := release(); err == nil || !strings.Contains(err.Error(), "RELEASE_SIGNING_KEY") {
		t.Errorf("no key: %v", err)
	}
	other, _ := sign.Generate()
	t.Setenv("RELEASE_SIGNING_KEY", string(other.Marshal()))
	if err := release(); err == nil || !strings.Contains(err.Error(), "not in tenon.pub") {
		t.Errorf("foreign key: %v", err)
	}
	keyPath := filepath.Join(t.TempDir(), "k")
	os.WriteFile(keyPath, key, 0o600)
	k, _ := sign.ParsePrivate(key)
	pub := k.Public()
	pub.Retired = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	os.WriteFile(filepath.Join(dir, "tenon.pub"), sign.Ring{pub, other.Public()}.Marshal(), 0o644)
	retag(t, dir)
	err := run(context.Background(), []string{"release", "--dir", dir, "--offline", "--skip-audit", "--key", keyPath}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "retired") {
		t.Errorf("retired key through --key: %v", err)
	}
}

// TestReleaseSigstore: with release.signing.sigstore, cosign signs
// SHA256SUMS; its bundle ships but is not in SHA256SUMS. A fake cosign
// records its arguments.
func TestReleaseSigstore(t *testing.T) {
	dir, key := signedApp(t, "localhost:5000/app")
	y, _ := os.ReadFile(filepath.Join(dir, "tenon.yaml"))
	os.WriteFile(filepath.Join(dir, "tenon.yaml"), []byte(strings.Replace(string(y), "public-key: tenon.pub", "public-key: tenon.pub, sigstore: true", 1)), 0o644)
	retag(t, dir)
	t.Setenv("RELEASE_SIGNING_KEY", string(key))
	var path []string
	for _, tool := range []string{"go", "git"} {
		p, err := exec.LookPath(tool)
		if err != nil {
			t.Skip(err)
		}
		path = append(path, filepath.Dir(p))
	}
	empty := t.TempDir()
	t.Setenv("PATH", strings.Join(append([]string{empty}, path...), string(os.PathListSeparator)))
	err := run(context.Background(), []string{"release", "--dir", dir, "--offline", "--skip-audit"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "cosign") {
		t.Fatalf("no cosign: %v", err)
	}
	fake := t.TempDir()
	log := filepath.Join(t.TempDir(), "cosign.log")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\nwhile [ $# -gt 0 ]; do\n  if [ \"$1\" = --bundle ]; then echo '{\"bundle\":1}' > \"$2\"; fi\n  shift\ndone\n"
	os.WriteFile(filepath.Join(fake, "cosign"), []byte(script), 0o755)
	t.Setenv("PATH", strings.Join(append([]string{fake}, path...), string(os.PathListSeparator)))
	t.Setenv("RELEASE_SIGNING_KEY", string(key)) // the first run took it out of the environment
	var out, errb strings.Builder
	if err := run(context.Background(), []string{"release", "--dir", dir, "--offline", "--skip-audit"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	dist := filepath.Join(dir, "dist")
	got, _ := os.ReadFile(log)
	if want := "sign-blob --yes --bundle " + filepath.Join(dist, "SHA256SUMS.cosign.bundle") + " " + filepath.Join(dist, "SHA256SUMS") + "\n"; string(got) != want {
		t.Errorf("cosign ran with %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(dist, "SHA256SUMS.cosign.bundle")); err != nil {
		t.Error(err)
	}
	if sums, _ := os.ReadFile(filepath.Join(dist, "SHA256SUMS")); strings.Contains(string(sums), "bundle") {
		t.Error("SHA256SUMS lists the cosign bundle")
	}
	if !strings.Contains(out.String(), "SHA256SUMS.cosign.bundle") {
		t.Errorf("output:\n%s", out.String())
	}
	pub := filepath.Join(dir, "tenon.pub")
	vout, err := verify("--key", pub, dist)
	if err != nil || !strings.Contains(vout, "info SHA256SUMS.cosign.bundle: present, not checked (tenon trusts only the project key)") {
		t.Errorf("verify: %v\n%s", err, vout)
	}
}

// TestReleaseVulns: an online release ships a govulncheck summary per
// target, listed in SHA256SUMS and the provenance, and verifies.
func TestReleaseVulns(t *testing.T) {
	dir, key := signedApp(t, "localhost:5000/app")
	t.Setenv("RELEASE_SIGNING_KEY", string(key))
	var out, errb strings.Builder
	if err := run(context.Background(), []string{"release", "--dir", dir, "--skip-audit"}, &out, &errb); err != nil {
		t.Fatalf("%v\n%s", err, errb.String())
	}
	dist := filepath.Join(dir, "dist")
	sums, _ := os.ReadFile(filepath.Join(dist, "SHA256SUMS"))
	prov, _ := os.ReadFile(filepath.Join(dist, "app_1.0.0.intoto.json"))
	for _, name := range []string{"app_1.0.0_linux_amd64.vulns", "app_1.0.0_windows_amd64.vulns"} {
		b, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(b), `{"name":"govulncheck-extract"`) {
			t.Errorf("%s starts with %.40q", name, b)
		}
		if !strings.Contains(string(sums), "  "+name+"\n") || !strings.Contains(string(prov), `"`+name+`"`) {
			t.Errorf("%s not in SHA256SUMS or the provenance", name)
		}
	}
	if got, err := verify("--key", filepath.Join(dir, "tenon.pub"), dist); err != nil {
		t.Errorf("verify: %v\n%s", err, got)
	}
}

// TestReferrerTypesKnownToGitLab: GitLab's registry refuses a manifest
// whose media type, artifactType or config type it does not know (its
// layers may have any type). The referrers a release pushes use types
// from its list (gitlab-org/container-registry, media_types migrations).
func TestReferrerTypesKnownToGitLab(t *testing.T) {
	known := map[string]bool{
		oci.MediaTypeManifest: true, oci.MediaTypeEmpty: true,
		"application/json": true, "application/vnd.cyclonedx+json": true,
	}
	subject := oci.NewBlob(oci.MediaTypeManifest, []byte("{}"))
	for name, r := range map[string]oci.Referrer{
		"signature": signatureReferrer([]byte(`{"format":"x"}`), subject),
		"sbom":      sbomReferrer([]byte(`{}`), subject),
	} {
		var m struct {
			MediaType    string `json:"mediaType"`
			ArtifactType string `json:"artifactType"`
			Config       struct {
				MediaType string `json:"mediaType"`
			} `json:"config"`
		}
		if err := json.Unmarshal(r.Manifest.Data, &m, json.RejectUnknownMembers(false)); err != nil {
			t.Fatal(err)
		}
		for _, typ := range []string{m.MediaType, m.ArtifactType, m.Config.MediaType} {
			if !known[typ] {
				t.Errorf("%s referrer: GitLab does not know %q", name, typ)
			}
		}
	}
}
