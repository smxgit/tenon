package devui

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/devtest"
)

func failingResult(dir string) *devtest.Result {
	return &devtest.Result{
		Packages: []devtest.Package{
			{Path: "example.com/m/a", Dir: filepath.Join(dir, "a"), Status: devtest.Pass, Passed: 3, Coverage: 50},
			{Path: "example.com/m/shop", Dir: filepath.Join(dir, "shop"), Status: devtest.Fail, Coverage: -1, Failures: []devtest.Failure{
				{Test: "TestPrice", Output: "    shop_test.go:12: got <b>1</b>\n", File: "shop_test.go", Line: 12},
			}},
		},
		Passed: 3, Failed: 1, Took: 1900 * time.Millisecond,
	}
}

func testsUI(t *testing.T, o Options) *UI {
	t.Helper()
	if o.Addr == "" {
		o.Addr = "localhost:8080"
	}
	if o.App == nil {
		o.App = &fakeApp{bodies: map[string]string{"routes": routesJSON, "config": configJSON}}
	}
	return New(o)
}

func TestTestsPage(t *testing.T) {
	u := testsUI(t, Options{Dir: "/p"})
	u.SetTests(TestState{Last: failingResult("/p"), At: time.Now()})
	body := text(t, do(u, "GET", "/_tenon/tests", nil))
	for _, want := range []string{"example.com/m/a", "example.com/m/shop", "TestPrice", "got &lt;b&gt;1&lt;/b&gt;", `href="vscode://file/p/shop/shop_test.go:12"`, "3 passed, 1 failed"} {
		if !strings.Contains(body, want) {
			t.Errorf("tests page lacks %q", want)
		}
	}
}

func TestTestsBadge(t *testing.T) {
	u := testsUI(t, Options{})
	if body := text(t, do(u, "GET", "/_tenon/", nil)); strings.Contains(body, "Tests:") || strings.Contains(body, "Tests running") {
		t.Error("badge before any run")
	}
	u.SetTests(TestState{Running: true})
	if body := text(t, do(u, "GET", "/_tenon/", nil)); !strings.Contains(body, "Tests running…") {
		t.Error("no running badge")
	}
	u.SetTests(TestState{Last: failingResult("/p"), At: time.Now()})
	body := text(t, do(u, "GET", "/_tenon/", nil))
	if !strings.Contains(body, "Tests: 1 failed") {
		t.Error("no failed badge")
	}
	if !strings.Contains(body, `href="/_tenon/tests"`) || !strings.Contains(body, "3 passed, 1 failed (example.com/m/shop)") {
		t.Error("no Tests card on the overview")
	}
}

// A partial run keeps the results of the packages it did not run.
func TestTestsMergeRuns(t *testing.T) {
	u := testsUI(t, Options{})
	u.SetTests(TestState{Last: failingResult("/p"), At: time.Now()})
	u.SetTests(TestState{Last: &devtest.Result{Packages: []devtest.Package{{Path: "example.com/m/a", Status: devtest.Pass, Passed: 4}}, Passed: 4}, At: time.Now()})
	body := text(t, do(u, "GET", "/_tenon/", nil))
	if !strings.Contains(body, "Tests: 1 failed") {
		t.Error("shop's failure was forgotten")
	}
	u.SetTests(TestState{Last: &devtest.Result{Packages: []devtest.Package{{Path: "example.com/m/a", Status: devtest.Pass, Passed: 4}}, Passed: 4}, Full: true, At: time.Now()})
	if body := text(t, do(u, "GET", "/_tenon/", nil)); !strings.Contains(body, "Tests: 4 passed") {
		t.Error("a full run does not replace")
	}
}

func TestRunAll(t *testing.T) {
	n := 0
	u := testsUI(t, Options{RunAll: func() { n++ }})
	if body := text(t, do(u, "GET", "/_tenon/tests", nil)); !strings.Contains(body, "Run all") {
		t.Error("no Run all button")
	}
	code, loc := post(u, "/_tenon/tests/run", nil)
	if code != 303 || loc != "/_tenon/tests" || n != 1 {
		t.Errorf("%d %q, calls %d", code, loc, n)
	}
}

func TestEditorTemplate(t *testing.T) {
	u := testsUI(t, Options{Editor: "idea://open?file={file}&line={line}"})
	u.SetTests(TestState{Last: failingResult("/my dir"), At: time.Now()})
	if body := text(t, do(u, "GET", "/_tenon/tests", nil)); !strings.Contains(body, `href="idea://open?file=/my%20dir/shop/shop_test.go&amp;line=12"`) {
		t.Errorf("no idea link:\n%s", body)
	}
	u = testsUI(t, Options{Editor: "javascript:alert('{file}')"})
	u.SetTests(TestState{Last: failingResult("/p"), At: time.Now()})
	if body := text(t, do(u, "GET", "/_tenon/tests", nil)); strings.Contains(body, "javascript:") || !strings.Contains(body, "shop_test.go:12") {
		t.Error("unsafe editor link")
	}
}

func TestTestsOff(t *testing.T) {
	u := testsUI(t, Options{})
	u.SetTests(TestState{Off: true})
	if body := text(t, do(u, "GET", "/_tenon/tests", nil)); !strings.Contains(body, "Continuous tests are off") {
		t.Error("no off notice")
	}
	if body := text(t, do(u, "GET", "/_tenon/", nil)); strings.Contains(body, "Tests:") {
		t.Error("badge while off")
	}
}

func coverProject(t *testing.T) (string, *devtest.Coverage) {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "a"), 0o755)
	src := "package a\n\nfunc One() int { return 1 }\n\nfunc Two() int { return 2 }\n"
	if err := os.WriteFile(filepath.Join(dir, "a", "a.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := devtest.ParseProfile(strings.NewReader("mode: set\nexample.com/m/a/a.go:3.18,3.32 1 1\nexample.com/m/a/a.go:5.18,5.32 1 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	var c devtest.Coverage
	c.Merge([]devtest.Package{{Path: "example.com/m/a", Status: devtest.Pass}}, p)
	return dir, &c
}

func TestCoveragePages(t *testing.T) {
	dir, cov := coverProject(t)
	u := testsUI(t, Options{Dir: dir, Module: "example.com/m"})
	u.SetTests(TestState{Last: &devtest.Result{Packages: []devtest.Package{{Path: "example.com/m/a", Dir: filepath.Join(dir, "a"), Status: devtest.Pass, Passed: 1, Coverage: 50}}, Passed: 1}, Coverage: cov, At: time.Now()})
	body := text(t, do(u, "GET", "/_tenon/tests", nil))
	if !strings.Contains(body, "50.0%") || !strings.Contains(body, "1 of 2 statements") {
		t.Errorf("tests page coverage:\n%s", body)
	}
	body = text(t, do(u, "GET", "/_tenon/tests/cover?pkg="+url.QueryEscape("example.com/m/a"), nil))
	if !strings.Contains(body, "a/a.go") {
		t.Errorf("package page:\n%s", body)
	}
	body = text(t, do(u, "GET", "/_tenon/tests/cover?file="+url.QueryEscape("example.com/m/a/a.go"), nil))
	if !strings.Contains(body, `class="hit"`) || !strings.Contains(body, `class="miss"`) || !strings.Contains(body, "func Two() int") {
		t.Errorf("file page:\n%s", body)
	}
	// Lines are blocks: a newline between them would show as an empty line.
	if strings.Contains(body, "</span></span>\n<span") {
		t.Error("empty line between source lines")
	}
}

func TestCoverageOutsideProject(t *testing.T) {
	dir, cov := coverProject(t)
	u := testsUI(t, Options{Dir: dir, Module: "example.com/m"})
	u.SetTests(TestState{Coverage: cov})
	for _, f := range []string{"other.org/x/y.go", "example.com/m/../../etc/passwd", "example.com/m/a/missing.go", "example.com/mother/a.go"} {
		if res := do(u, "GET", "/_tenon/tests/cover?file="+url.QueryEscape(f), nil); res.StatusCode != 404 {
			t.Errorf("%s = %d", f, res.StatusCode)
		}
	}
}

// The source view shows only files the coverage profile names: a page of
// the application, same origin as the Dev UI, cannot read .env with it.
func TestCoverageOnlyProfiledFiles(t *testing.T) {
	dir, cov := coverProject(t)
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("TENON_SECRET=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	u := testsUI(t, Options{Dir: dir, Module: "example.com/m"})
	u.SetTests(TestState{Coverage: cov})
	for _, f := range []string{"example.com/m/.env", "example.com/m/go.mod"} {
		if res := do(u, "GET", "/_tenon/tests/cover?file="+url.QueryEscape(f), nil); res.StatusCode != 404 {
			t.Errorf("%s = %d", f, res.StatusCode)
		}
	}
}
