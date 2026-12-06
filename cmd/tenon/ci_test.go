package main

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/smxgit/tenon/internal/ci"
)

// ciApp is the test application of internal/build with extra files, in a
// git repository, tagged when tag is set.
func ciApp(t *testing.T, files map[string]string, tag string) string {
	t.Helper()
	if testing.Short() {
		t.Skip("runs go vet, go test and builds")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS("../../internal/build/testdata/app")); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644)
	}
	cmds := [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-qm", "init"}}
	if tag != "" {
		cmds = append(cmds, []string{"tag", tag})
	}
	for _, args := range cmds {
		cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	return dir
}

func TestCIBranch(t *testing.T) {
	dir := ciApp(t, map[string]string{"tenon.yaml": "build:\n  targets: [linux/amd64]\n"}, "")
	var out strings.Builder
	err := runCI(context.Background(), ciOptions{Dir: dir, Out: "dist", Offline: true, Env: ci.Env{Platform: "github", Branch: "main"}}, &out, &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, want := range []string{"== generate --check", "== go vet", "== go test", "== audit", "audit: 0 blocking", "== build", "linux_amd64/app"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "arrives in v0.7") {
		t.Error("the audit placeholder is still there")
	}
	for _, f := range []string{"reports/junit.xml", "reports/coverage.xml", "reports/audit.sarif", "linux_amd64/app"} {
		if _, err := os.Stat(filepath.Join(dir, "dist", f)); err != nil {
			t.Errorf("dist/%s: %v", f, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "dist", "SHA256SUMS")); err == nil {
		t.Error("a branch pipeline released")
	}
}

func TestCITestFailure(t *testing.T) {
	dir := ciApp(t, map[string]string{"main_test.go": "package main\n\nimport \"testing\"\n\nfunc TestFails(t *testing.T) { t.Fatal(\"boom\") }\n"}, "")
	var out strings.Builder
	err := runCI(context.Background(), ciOptions{Dir: dir, Out: "dist", Offline: true}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "example.com/app") {
		t.Fatalf("err = %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "boom") {
		t.Errorf("the failing test's output is not shown:\n%s", out.String())
	}
	junit, _ := os.ReadFile(filepath.Join(dir, "dist/reports/junit.xml"))
	if !strings.Contains(string(junit), `name="TestFails"`) || !strings.Contains(string(junit), "boom") {
		t.Errorf("junit.xml:\n%s", junit)
	}
	if strings.Contains(out.String(), "== build") {
		t.Error("the pipeline went on after the tests failed")
	}
}

func TestCITagPublishes(t *testing.T) {
	var mu sync.Mutex
	var uploads []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("%s %s without the token", r.Method, r.URL)
		}
		switch {
		case r.Method == "GET":
			http.NotFound(w, r)
		case r.URL.Path == "/repos/acme/shop/releases":
			w.WriteHeader(201)
			json.MarshalWrite(w, map[string]any{"id": 1, "upload_url": srv.URL + "/up{?name,label}"})
		case r.URL.Path == "/up":
			name := r.URL.Query().Get("name")
			uploads = append(uploads, name)
			w.WriteHeader(201)
			json.MarshalWrite(w, map[string]any{"name": name, "browser_download_url": "https://github.example/dl/" + name})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	dir := ciApp(t, map[string]string{"tenon.yaml": "build:\n  targets: [darwin/arm64]\n  outputs:\n    archives:\n    installers: [homebrew]\n"}, "v1.0.0")
	env := ci.Env{Platform: "github", Tag: "v1.0.0", Commit: "c0ffee", Repository: "acme/shop", ServerURL: "https://github.example", APIURL: srv.URL, Token: "tok",
		RunURL: "https://github.example/acme/shop/actions/runs/5"}
	var out strings.Builder
	if err := runCI(context.Background(), ciOptions{Dir: dir, Out: "dist", Offline: true, Env: env, HTTP: srv.Client()}, &out, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, want := range []string{"app_1.0.0_darwin_arm64.tar.gz", "app_1.0.0_installers.tar.gz", "SHA256SUMS", "app_1.0.0_darwin_arm64.cdx.json", "app_1.0.0.intoto.json"} {
		if !slices.Contains(uploads, want) {
			t.Errorf("uploads %q lack %s", uploads, want)
		}
	}
	rb, _ := os.ReadFile(filepath.Join(dir, "dist/installers/homebrew/app.rb"))
	if !strings.Contains(string(rb), "https://github.example/acme/shop/releases/download/v1.0.0/app_1.0.0_darwin_arm64.tar.gz") {
		t.Errorf("formula:\n%s", rb)
	}
	prov, _ := os.ReadFile(filepath.Join(dir, "dist/app_1.0.0.intoto.json"))
	for _, want := range []string{`"https://github.com/smxgit/tenon/ci/github"`, `"invocationId": "https://github.example/acme/shop/actions/runs/5"`,
		`"git+https://github.example/acme/shop@refs/tags/v1.0.0"`} {
		if !strings.Contains(string(prov), want) {
			t.Errorf("provenance lacks %s:\n%s", want, prov)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "dist/reports/junit.xml")); err != nil {
		t.Errorf("the release removed the reports: %v", err)
	}
	if strings.Contains(out.String(), "== build") {
		t.Error("a tag pipeline built twice")
	}
}

func TestCIUnknownForge(t *testing.T) {
	dir := ciApp(t, map[string]string{"tenon.yaml": "build:\n  targets: [linux/amd64]\n  outputs:\n    archives:\n"}, "v1.0.0")
	var out strings.Builder
	err := runCI(context.Background(), ciOptions{Dir: dir, Out: "dist", Offline: true, SkipTests: true, Env: ci.Env{Platform: "jenkins", Tag: "v1.0.0"}}, &out, &out)
	if err != nil || !strings.Contains(out.String(), "dist/ only") {
		t.Errorf("err %v\n%s", err, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "dist/SHA256SUMS")); err != nil {
		t.Errorf("no release in dist/: %v", err)
	}
}

func TestCIInit(t *testing.T) {
	dir := t.TempDir()
	if err := run(context.Background(), []string{"ci", "init", "--platform", "gitlab", "--dir", dir}, &strings.Builder{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitlab-ci.yml")); err != nil {
		t.Fatal(err)
	}
	err := run(context.Background(), []string{"ci", "init", "--platform", "gitlab", "--dir", dir}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "exists") {
		t.Errorf("second init: %v", err)
	}
	if err := run(context.Background(), []string{"ci", "init", "--platform", "shell", "--dir", dir}, &strings.Builder{}, &strings.Builder{}); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "ci.sh")); err != nil || fi.Mode()&0o100 == 0 {
		t.Errorf("ci.sh: %v %v", fi, err)
	}
}

func TestReleaseBudget(t *testing.T) {
	dir := ciApp(t, map[string]string{"tenon.yaml": "build:\n  max-size: 1KB\n  targets: [linux/amd64]\n  outputs:\n    archives:\n"}, "v1.0.0")
	err := run(context.Background(), []string{"release", "--dir", dir, "--offline"}, &strings.Builder{}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "max-size") {
		t.Errorf("over budget: %v", err)
	}
}

func TestCITagMismatch(t *testing.T) {
	dir := ciApp(t, map[string]string{"tenon.yaml": "build:\n  targets: [linux/amd64]\n  outputs:\n    archives:\n"}, "v1.0.0")
	var out strings.Builder
	err := runCI(context.Background(), ciOptions{Dir: dir, Out: "dist", Offline: true, SkipTests: true, Env: ci.Env{Platform: "jenkins", Tag: "v2.0.0"}}, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "v2.0.0") || !strings.Contains(err.Error(), "v1.0.0") {
		t.Errorf("err %v\n%s", err, out.String())
	}
}

func TestCITagWithoutYAML(t *testing.T) {
	dir := ciApp(t, nil, "v1.0.0")
	var out strings.Builder
	if err := runCI(context.Background(), ciOptions{Dir: dir, Out: "dist", Offline: true, SkipTests: true, Env: ci.Env{Platform: "jenkins", Tag: "v1.0.0"}}, &out, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "is not released") || !strings.Contains(out.String(), "== build") {
		t.Errorf("output:\n%s", out.String())
	}
}

// TestCIScheduled: a scheduled pipeline audits the latest v* tag in a
// worktree, the application in the same subdirectory, and nothing else.
func TestCIScheduled(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go and git")
	}
	repo := t.TempDir()
	app := filepath.Join(repo, "app")
	if err := os.CopyFS(app, os.DirFS("../../internal/build/testdata/app")); err != nil {
		t.Fatal(err)
	}
	g := func(args ...string) {
		t.Helper()
		if err := git(repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	g("init", "-q")
	g("add", "-A")
	g("commit", "-qm", "init")
	g("tag", "v1.0.0")
	// A committed signing key after the tag: the audit of HEAD fails.
	os.WriteFile(filepath.Join(app, "notes.txt"), []byte("ml-dsa-65 "+strings.Repeat("A", 43)+"=\n"), 0o644)
	g("add", "-A")
	g("commit", "-qm", "secret")
	env := ci.Env{Platform: "github", Branch: "main", Scheduled: true}
	ciRun := func() (string, error) {
		var out strings.Builder
		err := runCI(context.Background(), ciOptions{Dir: app, Out: "dist", Offline: true, Env: env}, &out, &out)
		return out.String(), err
	}
	worktrees := func() int {
		cmd := exec.Command("git", "worktree", "list")
		cmd.Dir = repo
		b, _ := cmd.Output()
		return strings.Count(string(b), "\n")
	}
	out, err := ciRun()
	if err != nil || !strings.Contains(out, "scheduled: audit of v1.0.0") || strings.Contains(out, "== go vet") {
		t.Errorf("tag v1.0.0: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(app, "dist", "reports", "audit.sarif")); err != nil {
		t.Errorf("SARIF report: %v", err)
	}
	if n := worktrees(); n != 1 {
		t.Errorf("%d worktrees left", n)
	}
	g("tag", "v1.1.0")
	if out, err := ciRun(); err == nil || !strings.Contains(out, "scheduled: audit of v1.1.0") {
		t.Errorf("tag v1.1.0 with a secret: %v\n%s", err, out)
	}
	if n := worktrees(); n != 1 {
		t.Errorf("%d worktrees left after a failure", n)
	}
	g("tag", "-d", "v1.0.0")
	g("tag", "-d", "v1.1.0")
	if out, err := ciRun(); err == nil || !strings.Contains(out, "scheduled: no v* tag, audit of the checkout") {
		t.Errorf("no tag: %v\n%s", err, out)
	}
}

func TestLatestRelease(t *testing.T) {
	for _, c := range []struct {
		tags []string
		want string
	}{
		{[]string{"v0.9.0", "v1.0.0", "v1.0.0-rc1", "v1.2.0", "v1.10.0-beta", "v2", "vnext"}, "v1.2.0"},
		{[]string{"v1.0.0-rc1", "v1.0.0"}, "v1.0.0"},
		{[]string{"v1.10.0", "v1.9.0"}, "v1.10.0"},
		{[]string{"v1.0.0-rc.2", "v1.0.0-rc.10", "v1.0.0-beta"}, "v1.0.0-rc.10"},
		{[]string{"v1.0.0+build", "v01.0.0", "vnext"}, ""},
		{nil, ""},
	} {
		if got := latestRelease(c.tags); got != c.want {
			t.Errorf("%v: got %q, want %q", c.tags, got, c.want)
		}
	}
}
