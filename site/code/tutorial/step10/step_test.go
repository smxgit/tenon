package main

import (
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

// What step 10's page says about production: migrations run as a step of
// their own (TENON_MIGRATE=up), then the application serves with the
// prod profile and its configuration from the environment.
func TestProduction(t *testing.T) {
	dir := t.TempDir()
	env := []string{"TENON_PROFILE=prod",
		"TENON_DATASOURCE_URL=sqlite:" + filepath.Join(dir, "bookshelf.db"),
		"TENON_FILES_DIR=" + filepath.Join(dir, "files")}
	err := tenon.RunContext(context.Background(), wire, tenon.Embed(assets),
		tenon.WithConfig(config.Options{Env: append(env, "TENON_MIGRATE=up"), Args: []string{}, SecretDirs: []string{}}),
		tenon.WithLogOutput(io.Discard), tenon.WithInspectOutput(io.Discard))
	if err != nil {
		t.Fatalf("TENON_MIGRATE=up: %v", err)
	}
	base := tutorialtest.StartEnv(t, wire, assets, env)
	if code, _ := tutorialtest.Get(t, base+"/login"); code != 200 {
		t.Errorf("GET /login = %d", code)
	}
	if code, _, body := tutorialtest.Post(t, base+"/signup", url.Values{"email": {"ada@example.com"}, "password": {"correct horse battery"}}); code != 303 {
		t.Errorf("sign up in production = %d:\n%s", code, body)
	}
}

// tenon build turns step 10 into a binary, within the size of tenon.yaml.
func TestBuild(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the application")
	}
	root, err := filepath.Abs("../../../..")
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "tenon")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/smxgit/tenon/cmd/tenon").CombinedOutput(); err != nil {
		t.Fatalf("build tenon: %v\n%s", err, out)
	}
	// The step as the reader's module: its files, a go.mod, the checksums
	// of site/code.
	app := filepath.Join(tmp, "bookshelf")
	if err := os.CopyFS(app, os.DirFS(".")); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(app, "step_test.go"))
	gomod := "module bookshelf\n\ngo 1.27\n\nrequire (\n\tgithub.com/smxgit/tenon v0.0.0\n\tgithub.com/smxgit/tenon/starters/sqlite v0.0.0\n)\n\n" +
		"replace github.com/smxgit/tenon => " + root + "\n\nreplace github.com/smxgit/tenon/starters/sqlite => " + filepath.Join(root, "starters", "sqlite") + "\n"
	if err := os.WriteFile(filepath.Join(app, "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	sum, err := os.ReadFile("../../go.sum")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(app, "go.sum"), sum, 0o644)
	tidy := exec.Command("go", "mod", "tidy")
	tidy.Dir = app
	if out, err := tidy.CombinedOutput(); err != nil {
		t.Fatalf("go mod tidy: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "build", "-dir", app, "-out", filepath.Join(tmp, "dist"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("tenon build: %v\n%s", err, out)
	}
	name := "bookshelf"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if _, err := os.Stat(filepath.Join(tmp, "dist", runtime.GOOS+"_"+runtime.GOARCH, name)); err != nil {
		t.Errorf("no binary: %v\n%s", err, out)
	}
	// tenon.yaml's budget is read.
	if !strings.Contains(string(out), "(budget 40.0 MB)") {
		t.Errorf("tenon build did not check build.max-size:\n%s", out)
	}
}
