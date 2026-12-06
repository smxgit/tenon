package audit

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGovulncheck(t *testing.T) {
	b, err := os.ReadFile("testdata/govulncheck.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		failOn         string
		block1, block2 bool
	}{
		{"reachable", true, false},
		{"any", true, true},
		{"never", false, false},
	} {
		fs, err := ParseGovulncheck(bytes.NewReader(b), c.failOn)
		if err != nil {
			t.Fatal(err)
		}
		if len(fs) != 2 {
			t.Fatalf("%s: %d findings, want one per OSV ID: %+v", c.failOn, len(fs), fs)
		}
		byID := map[string]Finding{}
		for _, f := range fs {
			if f.Check != "vulns" {
				t.Errorf("check %q", f.Check)
			}
			byID[f.Rule] = f
		}
		r, m := byID["GO-2026-0001"], byID["GO-2026-0002"]
		if r.Blocking != c.block1 || m.Blocking != c.block2 {
			t.Errorf("%s: blocking %v %v, want %v %v", c.failOn, r.Blocking, m.Blocking, c.block1, c.block2)
		}
		for _, want := range []string{"Header smuggling", "v0.9.3", "reachable", "example.com/web.ReadHeader", "main"} {
			if !strings.Contains(r.Message, want) {
				t.Errorf("message %q lacks %q", r.Message, want)
			}
		}
		if !strings.Contains(m.Message, "not reached") || !strings.Contains(m.Message, "v1.4.1") {
			t.Errorf("message %q", m.Message)
		}
	}
}

func TestParseGovulncheckBad(t *testing.T) {
	if _, err := ParseGovulncheck(strings.NewReader(`{"finding":`), "any"); err == nil {
		t.Error("truncated output: no error")
	}
	fs, err := ParseGovulncheck(strings.NewReader(`{"finding":{"osv":"GO-1","trace":[]}}`), "any")
	if err != nil || len(fs) != 1 || fs[0].Rule != "GO-1" {
		t.Errorf("finding without osv entry or trace: %+v %v", fs, err)
	}
}

func FuzzParseGovulncheck(f *testing.F) {
	b, _ := os.ReadFile("testdata/govulncheck.json")
	f.Add(b)
	f.Add([]byte(`{"finding":{"osv":"x","trace":[{}]}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		ParseGovulncheck(bytes.NewReader(b), "reachable")
	})
}

// fixtureDB is the test vulnerability database: GO-2099-0001 affects
// every version of fmt.Println.
func fixtureDB(t *testing.T) string {
	abs, err := filepath.Abs("testdata/vulndb")
	if err != nil {
		t.Fatal(err)
	}
	return "file://" + filepath.ToSlash(abs)
}

func TestExtractAndBinary(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary and runs govulncheck")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "app")
	cmd := exec.Command("go", "build", "-trimpath", "-o", bin, ".")
	cmd.Dir = "../build/testdata/app"
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	var out bytes.Buffer
	if err := Extract(context.Background(), bin, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out.String(), `{"name":"govulncheck-extract"`) {
		t.Fatalf("summary starts with %.60q", out.String())
	}
	summary := filepath.Join(dir, "app.vulns")
	os.WriteFile(summary, out.Bytes(), 0o644)
	for _, file := range []string{bin, summary} {
		fs, err := BinaryVulns(context.Background(), file, fixtureDB(t), "reachable")
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, f := range fs {
			found = found || strings.Contains(f.Message+f.Rule, "GO-2099-0001")
		}
		if !found {
			t.Errorf("%s: no GO-2099-0001 in %+v", file, fs)
		}
	}
}

func TestBinaryVulnsNotGo(t *testing.T) {
	if testing.Short() {
		t.Skip("runs govulncheck")
	}
	file := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(file, []byte("not a binary\n"), 0o644)
	_, err := BinaryVulns(context.Background(), file, fixtureDB(t), "reachable")
	if err == nil || !strings.Contains(err.Error(), "notes.txt") || strings.Contains(err.Error(), "Usage") {
		t.Errorf("error %v", err)
	}
}
