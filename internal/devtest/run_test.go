package devtest

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// module writes example.com/m: a, b (imports a), c (independent).
func module(t *testing.T, extra map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":      "module example.com/m\n\ngo 1.27\n",
		"a/a.go":      "package a\n\nfunc One() int { return 1 }\n\nfunc Two() int { return 2 }\n",
		"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {\n\tif One() != 1 {\n\t\tt.Fatal(\"one\")\n\t}\n}\n",
		"b/b.go":      "package b\n\nimport \"example.com/m/a\"\n\nfunc Three() int { return a.One() + a.Two() }\n",
		"c/c.go":      "package c\n\nfunc C() {}\n",
	}
	for k, v := range extra {
		files[k] = v
	}
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestAffected(t *testing.T) {
	dir := module(t, map[string]string{"d/d_test.go": "package d_test\n\nimport (\n\t\"testing\"\n\n\t\"example.com/m/c\"\n)\n\nfunc TestD(t *testing.T) { c.C() }\n", "d/d.go": "package d\n"})
	for _, c := range []struct {
		changed []string
		want    []string
		all     bool
	}{
		{[]string{"a/a.go"}, []string{"example.com/m/a", "example.com/m/b"}, false},
		{[]string{"c/c.go"}, []string{"example.com/m/c", "example.com/m/d"}, false},
		{[]string{"a/a_test.go"}, []string{"example.com/m/a"}, false},
		{[]string{"go.mod"}, nil, true},
		{[]string{"static/app.css", "templates/x.html"}, nil, false},
	} {
		pkgs, all, err := Affected(context.Background(), dir, c.changed)
		if err != nil {
			t.Fatal(err)
		}
		if all != c.all || !slices.Equal(pkgs, c.want) {
			t.Errorf("%v: %v all=%v, want %v all=%v", c.changed, pkgs, all, c.want, c.all)
		}
	}
}

func TestRun(t *testing.T) {
	dir := module(t, map[string]string{"c/c_test.go": "package c\n\nimport \"testing\"\n\nfunc TestC(t *testing.T) {\n\tt.Fatal(\"broken\")\n}\n"})
	r, err := Run(context.Background(), RunOptions{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if r.Passed != 1 || r.Failed != 1 || len(r.Packages) != 3 {
		t.Fatalf("%+v", r)
	}
	for _, p := range r.Packages {
		if p.Dir == "" {
			t.Errorf("%s: no Dir", p.Path)
		}
		if p.Path == "example.com/m/b" && p.Status != NoTests {
			t.Errorf("b has no tests, status %s", p.Status)
		}
		if p.Path == "example.com/m/c" && (p.Failures[0].File != "c_test.go" || p.Failures[0].Line != 6) {
			t.Errorf("failure %+v", p.Failures[0])
		}
	}
	if r.Took <= 0 {
		t.Error("no Took")
	}
}

func TestRunCanceled(t *testing.T) {
	dir := module(t, map[string]string{"c/c_test.go": "package c\n\nimport (\n\t\"testing\"\n\t\"time\"\n)\n\nfunc TestSlow(t *testing.T) { time.Sleep(60 * time.Second) }\n"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Result)
	go func() {
		r, _ := Run(ctx, RunOptions{Dir: dir, Pkgs: []string{"example.com/m/c"}})
		done <- r
	}()
	time.Sleep(3 * time.Second) // build and start the test binary
	cancel()
	select {
	case r := <-done:
		if !r.Canceled {
			t.Errorf("not canceled: %+v", r)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	// The test binary is gone: a new run of another package works.
	if r, err := Run(context.Background(), RunOptions{Dir: dir, Pkgs: []string{"example.com/m/a"}}); err != nil || r.Passed != 1 {
		t.Errorf("second run: %v %+v", err, r)
	}
}

func TestTestEnv(t *testing.T) {
	got := TestEnv([]string{"HOME=/h", "TENON_DEV_SOCKET=x", "TENON_SERVER_ADDR=y", "TENON_MANAGEMENT_ADDR=z", "TENON_EDITOR=w", "TENON_PROFILE=dev"})
	if !slices.Equal(got, []string{"HOME=/h", "TENON_PROFILE=dev"}) {
		t.Errorf("%v", got)
	}
}

func TestRunNoTestFilesIsNotAnError(t *testing.T) {
	dir := module(t, nil)
	r, err := Run(context.Background(), RunOptions{Dir: dir, Pkgs: []string{"example.com/m/c"}})
	if err != nil || r.Summary() != "no tests" || strings.Contains(r.Summary(), "error") {
		t.Errorf("%v %q", err, r.Summary())
	}
}
