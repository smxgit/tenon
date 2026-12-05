package dotenv

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParse(t *testing.T) {
	src := "\uFEFF# comment\n" +
		"\n" +
		"A=1\n" +
		"export B = two words  # trailing comment\n" +
		"C=x#not-a-comment\n" +
		"D=\n" +
		"E='literal $HOME \\n # kept'\n" +
		"F=\"tab\\tnl\\nq\\\"d\\$\\\\\" # comment\n" +
		"G=\"line1\nline2\"\n" +
		"H='multi\nline'\n" +
		"I=${OTHER:default}\n" +
		"J=\"cont\\\ninued\"\r\n" +
		"export=3\n" +
		"_k9=ok\n"
	got, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	want := []Entry{
		{"A", "1", 3},
		{"B", "two words", 4},
		{"C", "x#not-a-comment", 5},
		{"D", "", 6},
		{"E", `literal $HOME \n # kept`, 7},
		{"F", "tab\tnl\nq\"d$\\", 8},
		{"G", "line1\nline2", 9},
		{"H", "multi\nline", 11},
		{"I", "${OTHER:default}", 13},
		{"J", "continued", 14},
		{"export", "3", 16},
		{"_k9", "ok", 17},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Parse:\n got  %+v\n want %+v", got, want)
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, src string
		line      int
		msg       string
	}{
		{"no equals", "A=1\nB\n", 2, "expected '='"},
		{"bad key", "1A=x", 1, "expected KEY=value"},
		{"key with dash", "A-B=x", 1, "expected '='"},
		{"duplicate", "A=1\nA=2", 2, "duplicate key A (first set on line 1)"},
		{"unterminated single", "A='x\nB=1", 1, "unterminated single-quoted"},
		{"unterminated double", "A=\"x\nB=1", 1, "unterminated double-quoted"},
		{"bad escape", `A="\q"`, 1, `unknown escape sequence \q`},
		{"garbage after quote", "A='x' y", 1, "after the value"},
		{"nul byte", "A=\"\x00\"", 1, "NUL byte"},
		{"invalid utf8", "A=\xff", 1, "invalid UTF-8"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.src))
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("Parse(%q) error = %v, want *Error", tt.src, err)
			}
			if e.Line != tt.line || !strings.Contains(e.Msg, tt.msg) {
				t.Fatalf("Parse(%q) error = %v, want line %d containing %q", tt.src, err, tt.line, tt.msg)
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"", "A=1", "export B='x'\n# c\nC=\"a\\nb\" # d", "D=\"multi\nline\"", "E=x #c\nF=", "G='", `H="\`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		entries, err := Parse(src)
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("error %v is not *Error", err)
			}
			if lines := strings.Count(string(src), "\n") + 1; e.Line < 1 || e.Line > lines {
				t.Fatalf("error line %d out of range (%d lines)", e.Line, lines)
			}
			return
		}
		seen := map[string]bool{}
		prev := 0
		for _, e := range entries {
			if e.Key == "" || seen[e.Key] {
				t.Fatalf("empty or duplicate key %q", e.Key)
			}
			seen[e.Key] = true
			if e.Line <= prev {
				t.Fatalf("entry lines not increasing: %d after %d", e.Line, prev)
			}
			prev = e.Line
			if !utf8.ValidString(e.Value) || strings.IndexByte(e.Value, 0) >= 0 {
				t.Fatalf("bad value %q", e.Value)
			}
		}
	})
}
