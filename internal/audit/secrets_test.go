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

// samples are secrets of each kind, assembled at run time so that this
// repository's own scan finds none.
func samples() map[string]string {
	r := func(s string, n int) string { return strings.Repeat(s, n) }
	return map[string]string{
		"private key":         "-----BEGIN " + "RSA PRIVATE KEY-----",
		"AWS access key":      "AKIA" + r("Q", 16),
		"GitHub token":        "ghp" + "_" + r("a1", 18),
		"GitLab token":        "glpat" + "-" + r("x", 20),
		"Slack token":         "xoxb" + "-" + r("12", 6),
		"Stripe live key":     "sk" + "_live_" + r("A", 24),
		"Google API key":      "AIza" + r("b", 35),
		"GitHub fine-grained": "github" + "_pat_" + r("c", 22) + "_" + r("d", 59),
		"Tenon signing key":   "ml-dsa" + "-65 " + r("A", 43) + "=",
	}
}

func TestScanSecrets(t *testing.T) {
	for kind, s := range samples() {
		fs := ScanSecrets("conf/app.env", []byte("first line\nTOKEN="+s+"\n"))
		if len(fs) != 1 {
			t.Errorf("%s: %d findings", kind, len(fs))
			continue
		}
		f := fs[0]
		if f.Check != "secrets" || f.Rule != "secret" || f.File != "conf/app.env" || f.Line != 2 || !f.Blocking {
			t.Errorf("%s: %+v", kind, f)
		}
		if strings.Contains(f.Message, s) || strings.Contains(f.Message, s[len(s)-8:]) {
			t.Errorf("%s: the message shows the secret: %q", kind, f.Message)
		}
	}
	if fs := ScanSecrets("a.go", []byte("ghp_short\nAKIAlowercase\n")); len(fs) != 0 {
		t.Errorf("false positives: %+v", fs)
	}
	s := samples()["GitHub token"]
	fs := ScanSecrets("a.yaml", []byte("# tenon:allow secret fixture for the docs\ntoken: "+s+"\nother: "+s+" # tenon:allow secret\n"))
	if len(fs) != 2 || fs[0].Allowed != "fixture for the docs" || fs[1].Allowed != "" {
		t.Errorf("exceptions: %+v", fs)
	}
	// A trailing exception covers its own line, not the next one.
	fs = ScanSecrets("a.yaml", []byte("a: "+s+" # tenon:allow secret documented sample\nb: "+s+"\n"))
	if len(fs) != 2 || fs[0].Allowed != "documented sample" || fs[1].Allowed != "" {
		t.Errorf("trailing exception: %+v", fs)
	}
}

func TestSecretsSkips(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	s := samples()["AWS access key"]
	write := func(name string, b []byte) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("app.env", []byte("KEY="+s+"\n"))
	write("testdata/fixture.env", []byte("KEY="+s+"\n"))
	write("img.png", append([]byte("\x89PNG\x00\x00"), s...))
	write("big.txt", append(bytes.Repeat([]byte("a"), 5<<20+1), s...))
	write("untracked.env", []byte("KEY="+s+"\n"))
	git("add", "app.env", "testdata/fixture.env", "img.png", "big.txt")
	fs, skipped, err := Secrets(context.Background(), dir, []string{"testdata/**"})
	if err != nil {
		t.Fatal(err)
	}
	if len(fs) != 1 || fs[0].File != "app.env" {
		t.Errorf("findings %+v", fs)
	}
	if skipped != 2 {
		t.Errorf("skipped %d, want the binary and the big file", skipped)
	}
}

func TestMatchGlob(t *testing.T) {
	for _, c := range []struct {
		pattern, name string
		want          bool
	}{
		{"testdata/**", "testdata/a/b.env", true},
		{"testdata/**", "testdata", true},
		{"**/fixtures/*.pem", "x/y/fixtures/k.pem", true},
		{"**/fixtures/*.pem", "fixtures/k.pem", true},
		{"*.env", "a/b.env", false},
		{"docs/*.md", "docs/a.md", true},
	} {
		if got := matchGlob(c.pattern, c.name); got != c.want {
			t.Errorf("matchGlob(%q, %q) = %v", c.pattern, c.name, got)
		}
	}
}

// TestScanBinary: in a Go binary, strings sit end to end with no
// separator, so the formats match without word boundaries.
func TestScanBinary(t *testing.T) {
	s := samples()["GitHub token"]
	b := []byte("\x00\x01runtime.mainabc" + s + "net/httpGET\x00")
	fs := ScanBinary("linux_amd64/app", b)
	if len(fs) != 1 || fs[0].Rule != "secret" || fs[0].File != "linux_amd64/app" || fs[0].Line != 0 || !strings.HasPrefix(fs[0].Message, "GitHub token") {
		t.Errorf("%+v", fs)
	}
	if fs := ScanBinary("app", []byte("\x00ghp_tooshort\x00AKIA\x00")); len(fs) != 0 {
		t.Errorf("false positives: %+v", fs)
	}
}

// TestSecretsLinksAndErrors: a tracked symbolic link is not followed; a
// tracked file that cannot be read blocks with its error.
func TestSecretsLinksAndErrors(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	os.WriteFile(filepath.Join(outside, "creds.env"), []byte("KEY="+samples()["AWS access key"]+"\n"), 0o644)
	if err := os.Symlink(filepath.Join(outside, "creds.env"), filepath.Join(dir, "link.env")); err != nil {
		t.Skip(err)
	}
	os.WriteFile(filepath.Join(dir, "locked.env"), []byte("x\n"), 0o644)
	git("add", "link.env", "locked.env")
	os.Chmod(filepath.Join(dir, "locked.env"), 0)
	t.Cleanup(func() { os.Chmod(filepath.Join(dir, "locked.env"), 0o644) })
	fs, _, err := Secrets(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	if len(fs) != 1 || fs[0].File != "locked.env" || !fs[0].Blocking || !strings.Contains(fs[0].Message, "permission denied") {
		t.Errorf("%+v", fs)
	}
}
