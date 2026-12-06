package textdiff

import (
	"strconv"
	"strings"
	"testing"
)

func lines(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		b.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	return b.String()
}

func TestEqual(t *testing.T) {
	if d := Unified("a", "b", []byte("x\n"), []byte("x\n")); d != "" {
		t.Errorf("Unified = %q, want empty", d)
	}
}

func TestInsertInMiddle(t *testing.T) {
	old := lines(10)
	new := strings.Replace(old, "line 5\n", "line 5\ninserted\n", 1)
	got := Unified("main.go", "main.go", []byte(old), []byte(new))
	want := "--- main.go\n+++ main.go\n@@ -3,6 +3,7 @@\n line 3\n line 4\n line 5\n+inserted\n line 6\n line 7\n line 8\n"
	if got != want {
		t.Errorf("Unified =\n%s\nwant\n%s", got, want)
	}
}

func TestNewFile(t *testing.T) {
	got := Unified("/dev/null", "README.md", nil, []byte("a\nb\n"))
	want := "--- /dev/null\n+++ README.md\n@@ -0,0 +1,2 @@\n+a\n+b\n"
	if got != want {
		t.Errorf("Unified =\n%s\nwant\n%s", got, want)
	}
}

func TestNoFinalNewline(t *testing.T) {
	got := Unified("a", "a", []byte("x\ny"), []byte("x\ny\nz\n"))
	if !strings.Contains(got, "-y\n\\ No newline at end of file\n+y\n+z\n") {
		t.Errorf("Unified =\n%s", got)
	}
}

func TestTwoHunks(t *testing.T) {
	old := lines(30)
	new := strings.Replace(strings.Replace(old, "line 2\n", "two\n", 1), "line 28\n", "twenty-eight\n", 1)
	got := Unified("a", "a", []byte(old), []byte(new))
	if strings.Count(got, "@@ -") != 2 {
		t.Errorf("want 2 hunks:\n%s", got)
	}
	if !patchEquals(old, got, new) {
		t.Errorf("patch does not give the new text:\n%s", got)
	}
}

// patch applies a unified diff made by Unified to old.
func patch(old, diff string) string {
	oldLines := splitKeep(old)
	var out []string
	pos := 0 // next old line to copy
	rest := strings.Split(diff, "\n")
	for i := 0; i < len(rest); i++ {
		l := rest[i]
		if !strings.HasPrefix(l, "@@ -") {
			continue
		}
		var start int
		f := strings.Fields(l)[1][1:]
		start, _ = strconv.Atoi(strings.Split(f, ",")[0])
		if strings.HasSuffix(f, ",0") {
			start++ // an empty range names the line before
		}
		for pos < start-1 {
			out = append(out, oldLines[pos])
			pos++
		}
		for i+1 < len(rest) && rest[i+1] != "" && !strings.HasPrefix(rest[i+1], "@@") {
			i++
			l := rest[i]
			noNL := i+1 < len(rest) && strings.HasPrefix(rest[i+1], `\ `)
			switch l[0] {
			case ' ':
				out = append(out, oldLines[pos])
				pos++
			case '-':
				pos++
			case '+':
				if noNL {
					out = append(out, l[1:])
				} else {
					out = append(out, l[1:]+"\n")
				}
			case '\\':
			}
		}
	}
	out = append(out, oldLines[pos:]...)
	return strings.Join(out, "")
}

func splitKeep(s string) []string {
	var out []string
	for s != "" {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:i+1])
		s = s[i+1:]
	}
	return out
}

func patchEquals(old, diff, new string) bool { return patch(old, diff) == new }

func FuzzUnified(f *testing.F) {
	f.Add("a\nb\nc\n", "a\nc\nd\n")
	f.Add("", "x")
	f.Add(lines(20), strings.Replace(lines(20), "line 9\n", "", 1))
	f.Fuzz(func(t *testing.T, a, b string) {
		d := Unified("a", "b", []byte(a), []byte(b))
		if (d == "") != (a == b) {
			t.Fatalf("empty diff for different texts, or the reverse")
		}
		if strings.Contains(a, "\r") || strings.Contains(b, "\r") {
			return
		}
		if got := patch(a, d); got != b {
			t.Fatalf("patch(a, diff) = %q, want %q\ndiff:\n%s", got, b, d)
		}
	})
}
