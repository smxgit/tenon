package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// auditApp writes a module with files in a temporary directory, in a git
// repository when git is true.
func auditApp(t *testing.T, files map[string]string, git bool) string {
	t.Helper()
	if testing.Short() {
		t.Skip("type-checks and runs go")
	}
	dir := t.TempDir()
	for name, content := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if git {
		for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, b)
			}
		}
	}
	return dir
}

func TestAuditCleanApp(t *testing.T) {
	dir := ciApp(t, nil, "")
	var out strings.Builder
	sarif := filepath.Join(t.TempDir(), "audit.sarif")
	_, err := runAudit(context.Background(), auditOptions{Dir: dir, Offline: true, SARIF: sarif}, &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	for _, want := range []string{"warn  vulns", "warn  assets", "--offline", "doctor: not a Tenon application", "audit: 0 blocking"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if b, err := os.ReadFile(sarif); err != nil || !strings.Contains(string(b), `"2.1.0"`) {
		t.Errorf("sarif: %v", err)
	}
}

func TestAuditFindings(t *testing.T) {
	dir := auditApp(t, map[string]string{
		"go.mod": "module example.com/bad\n\ngo 1.27\n",
		"main.go": `package main

import (
	"crypto/tls"
	"fmt"
	"math/rand/v2"
)

func main() {
	c := &tls.Config{InsecureSkipVerify: true}
	//tenon:allow weak-rand only a demo
	token := rand.Int64()
	fmt.Println(c, token)
}
`,
		"broken/broken.go": "package broken\n\nfunc Broken( {\n",
	}, false)
	var out strings.Builder
	findings, err := runAudit(context.Background(), auditOptions{Dir: dir, Offline: true}, &out)
	if err == nil || !strings.Contains(err.Error(), "blocking") {
		t.Fatalf("err %v\n%s", err, out.String())
	}
	s := out.String()
	for _, want := range []string{"FAIL  rules", "main.go:10", "tls-insecure", "FAIL  base", "example.com/bad/broken", "Exceptions:", "weak-rand  only a demo", "warn  secrets", "not a git repository"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}
	if len(findings) == 0 {
		t.Error("no findings returned")
	}
}

func TestAuditNoNetwork(t *testing.T) {
	dir := auditApp(t, map[string]string{
		"go.mod":      "module example.com/net\n\ngo 1.27\n",
		"main.go":     "package main\n\nfunc main() {}\n",
		"assets.lock": "assets:\n  - name: htmx.org\n    ecosystem: npm\n    version: 4.0.2\n    file: static/htmx.js\n",
		"tenon.yaml":  "audit:\n  vulns: { db: \"file:///nonexistent/tenon-vulndb\" }\n",
	}, true)
	var out strings.Builder
	_, err := runAudit(context.Background(), auditOptions{Dir: dir, OSV: "http://127.0.0.1:1"}, &out)
	if err == nil {
		t.Fatalf("no error\n%s", out.String())
	}
	s := out.String()
	for _, want := range []string{"FAIL  assets", "FAIL  vulns", "--offline", "audit.vulns.db"} {
		if !strings.Contains(s, want) {
			t.Errorf("output lacks %q:\n%s", want, s)
		}
	}
}

func TestAuditReplace(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := auditApp(t, map[string]string{
		"go.mod": "module example.com/rep\n\ngo 1.27\n\nrequire github.com/smxgit/tenon v0.0.0\n\nreplace github.com/smxgit/tenon => " + root + "\n",
		"main.go": `package main

import "github.com/smxgit/tenon/config"

func main() { _ = config.InspectVar }
`,
	}, true)
	var out strings.Builder
	findings, _ := runAudit(context.Background(), auditOptions{Dir: dir, Offline: true}, &out)
	for _, f := range findings {
		if (f.Check == "base" || f.Check == "licenses") && f.Blocking {
			t.Errorf("finding %+v\n%s", f, out.String())
		}
	}
	if !strings.Contains(out.String(), "== audit: licenses") {
		t.Errorf("licences not checked:\n%s", out.String())
	}
}

func TestAuditFormatSARIF(t *testing.T) {
	dir := ciApp(t, nil, "")
	var out, errb strings.Builder
	err := run(context.Background(), []string{"audit", "--dir", dir, "--offline", "--format", "sarif"}, &out, &errb)
	if err != nil || !strings.HasPrefix(out.String(), "{") || !strings.Contains(out.String(), `"tenon audit"`) {
		t.Errorf("%v\n%s\n%s", err, out.String(), errb.String())
	}
	err = run(context.Background(), []string{"audit", "--format", "xml"}, &out, &errb)
	if err == nil || errors.Is(err, nil) {
		t.Error("--format xml accepted")
	}
}

func TestAuditUnknownDeny(t *testing.T) {
	dir := auditApp(t, map[string]string{
		"go.mod":     "module example.com/d\n\ngo 1.27\n",
		"main.go":    "package main\n\nfunc main() {}\n",
		"tenon.yaml": "audit:\n  licenses: { deny: [AGPL3] }\n",
	}, false)
	_, err := runAudit(context.Background(), auditOptions{Dir: dir, Offline: true}, &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "audit.licenses.deny") {
		t.Errorf("err %v", err)
	}
}

// TestAuditSecretsError: the error of the secret scan is shown.
func TestAuditSecretsError(t *testing.T) {
	dir := auditApp(t, map[string]string{"go.mod": "module example.com/e\n\ngo 1.27\n", "main.go": "package main\n\nfunc main() {}\n"}, false)
	var out strings.Builder
	runAudit(context.Background(), auditOptions{Dir: dir, Offline: true}, &out)
	if !strings.Contains(out.String(), "warn  secrets") || !strings.Contains(out.String(), "fatal: not a git repository") {
		t.Errorf("%s", out.String())
	}
}

// TestAuditBinary: --binary re-audits a shipped binary or its summary
// with govulncheck only, against the project's database when --dir has
// a project.
func TestAuditBinary(t *testing.T) {
	db, _ := filepath.Abs("../../internal/audit/testdata/vulndb")
	dir := auditApp(t, map[string]string{
		"go.mod":     "module example.com/app\n\ngo 1.27\n",
		"tenon.yaml": "audit: { vulns: { db: \"file://" + filepath.ToSlash(db) + "\" } }\n",
	}, false)
	bin := filepath.Join(t.TempDir(), "app")
	cmd := exec.Command("go", "build", "-trimpath", "-o", bin, ".")
	cmd.Dir = "../../internal/build/testdata/app"
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	var out, errb strings.Builder
	err := run(context.Background(), []string{"audit", "--dir", dir, "--binary", bin}, &out, &errb)
	if err == nil || !strings.Contains(out.String(), "GO-2099-0001") || strings.Contains(out.String(), "== audit: rules") {
		t.Errorf("binary: %v\n%s\n%s", err, out.String(), errb.String())
	}
	out.Reset()
	err = run(context.Background(), []string{"audit", "--dir", dir, "--binary", bin, "--format", "sarif"}, &out, &errb)
	if err == nil || !strings.HasPrefix(out.String(), "{") || !strings.Contains(out.String(), `"GO-2099-0001"`) {
		t.Errorf("sarif: %v\n%s", err, out.String())
	}
	// No project: the defaults apply; a file that is not a Go binary is
	// named in the error.
	notes := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(notes, []byte("text\n"), 0o644)
	err = run(context.Background(), []string{"audit", "--dir", t.TempDir(), "--binary", notes}, &out, &errb)
	if err == nil || !strings.Contains(err.Error()+out.String(), "notes.txt") {
		t.Errorf("not a binary: %v\n%s", err, out.String())
	}
}
