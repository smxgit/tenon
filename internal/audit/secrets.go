package audit

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// secretKinds are the known secret formats: no entropy guessing.
type secretKind struct {
	kind string
	re   *regexp.Regexp
}

var secretKinds = []secretKind{
	{"private key", regexp.MustCompile(`-----BEGIN (?:[A-Z]+ )?PRIVATE KEY-----`)},
	{"AWS access key", regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)},
	{"GitHub token", regexp.MustCompile(`\b(?:ghp|gho|ghs|ghu|ghr)_[A-Za-z0-9]{36}\b`)},
	{"GitHub token", regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9]{22}_[A-Za-z0-9]{59}\b`)},
	{"GitLab token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
	{"Slack token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{"Stripe live key", regexp.MustCompile(`\b[sr]k_live_[A-Za-z0-9]{24,}`)},
	{"Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	// The ML-DSA seed line of a tenon.key; tenon.pub has the same prefix
	// with a 2604-character public key.
	{"Tenon signing key", regexp.MustCompile(`\bml-dsa-65 [A-Za-z0-9+/]{43}=(?:[^A-Za-z0-9+/=]|$)`)},
}

// binaryKinds are secretKinds without word boundaries: a binary stores
// its strings end to end.
var binaryKinds = func() []secretKind {
	out := make([]secretKind, len(secretKinds))
	for i, k := range secretKinds {
		out[i] = secretKind{k.kind, regexp.MustCompile(strings.ReplaceAll(k.re.String(), `\b`, ""))}
	}
	return out
}()

// ScanBinary reports the known secret formats in a compiled file, such as
// the binary an image ships; findings have no line.
func ScanBinary(name string, b []byte) []Finding {
	var out []Finding
	seen := map[string]bool{}
	for _, k := range binaryKinds {
		if !seen[k.kind] && k.re.Match(b) {
			seen[k.kind] = true
			out = append(out, Finding{Check: "secrets", Rule: "secret", File: name, Blocking: true,
				Message: k.kind + " compiled into the binary"})
		}
	}
	return out
}

const allowSecret = "tenon:allow secret"

// ScanSecrets reports the known secret formats in b, the content of the
// file name. A finding names the kind of secret, never its value; an
// exception (tenon:allow secret <reason>, in any comment syntax, on the
// line or the line above) sets Allowed.
func ScanSecrets(name string, b []byte) []Finding {
	lines := bytes.Split(b, []byte("\n"))
	var out []Finding
	for i, line := range lines {
		seen := map[string]bool{}
		for _, k := range secretKinds {
			if seen[k.kind] || !k.re.Match(line) {
				continue
			}
			seen[k.kind] = true
			f := Finding{Check: "secrets", Rule: "secret", File: name, Line: i + 1, Blocking: true,
				Message: k.kind + " committed: revoke it, then remove it from the repository and its history"}
			for j, l := range [][]byte{line, prev(lines, i)} {
				before, reason, ok := strings.Cut(string(l), allowSecret)
				// Only an exception alone on the line above covers this one.
				if ok && strings.TrimSpace(reason) != "" && (j == 0 || strings.Trim(before, " \t#/-;*<!") == "") {
					f.Allowed = strings.TrimSpace(reason)
					break
				}
			}
			out = append(out, f)
		}
	}
	return out
}

func prev(lines [][]byte, i int) []byte {
	if i == 0 {
		return nil
	}
	return lines[i-1]
}

const (
	maxScan   = 5 << 20 // larger files are not scanned
	sniffSize = 8 << 10 // a NUL byte in the first bytes marks a binary file
)

// Secrets scans the files git tracks in dir, but those matching an ignore
// glob. Files over 5 MiB and binary files are skipped and counted.
func Secrets(ctx context.Context, dir string, ignore []string) ([]Finding, int, error) {
	cmd := exec.CommandContext(ctx, "git", "ls-files", "-z")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, 0, fmt.Errorf("git ls-files: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var findings []Finding
	skipped := 0
	for name := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if name == "" || slices.ContainsFunc(ignore, func(g string) bool { return matchGlob(g, name) }) {
			continue
		}
		b, ok, err := readText(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			findings = append(findings, Finding{Check: "secrets", Rule: "unreadable", File: name, Blocking: true,
				Message: "cannot be scanned: " + err.Error()})
			continue
		}
		if !ok {
			skipped++
			continue
		}
		findings = append(findings, ScanSecrets(name, b)...)
	}
	return findings, skipped, nil
}

// readText reads a file unless it is too large or binary; a tracked file
// deleted from the working tree reads as empty, and a symbolic link, a
// submodule or a device is not read.
func readText(file string) ([]byte, bool, error) {
	st, err := os.Lstat(file)
	if os.IsNotExist(err) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !st.Mode().IsRegular() {
		return nil, true, nil
	}
	if st.Size() > maxScan {
		return nil, false, nil
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return nil, false, err
	}
	if bytes.IndexByte(b[:min(len(b), sniffSize)], 0) >= 0 {
		return nil, false, nil
	}
	return b, true, nil
}

// matchGlob matches a slash path against a pattern of path.Match segments
// where "**" matches any number of segments, none included.
func matchGlob(pattern, name string) bool {
	return matchSegs(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchSegs(p, n []string) bool {
	for len(p) > 0 {
		if p[0] == "**" {
			for i := 0; i <= len(n); i++ {
				if matchSegs(p[1:], n[i:]) {
					return true
				}
			}
			return false
		}
		if len(n) == 0 {
			return false
		}
		if ok, _ := path.Match(p[0], n[0]); !ok {
			return false
		}
		p, n = p[1:], n[1:]
	}
	return len(n) == 0
}
