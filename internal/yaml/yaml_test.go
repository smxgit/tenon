package yaml

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// dump renders a node compactly: ~ for null, quoted scalars, {k: v} and [a].
func dump(n *Node) string {
	switch n.Kind {
	case Null:
		return "~"
	case Scalar:
		return strconv.Quote(n.Value)
	case Mapping:
		parts := make([]string, len(n.Pairs))
		for i, p := range n.Pairs {
			parts[i] = p.Key + ": " + dump(p.Value)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	case Sequence:
		parts := make([]string, len(n.Items))
		for i, it := range n.Items {
			parts[i] = dump(it)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return "?"
}

func TestParseValid(t *testing.T) {
	tests := []struct {
		name, src, want string
	}{
		{"empty", "", "~"},
		{"only comments", "# hello\n\n   # indented\n", "~"},
		{"document marker", "---\na: 1\n", `{a: "1"}`},
		{"bom", "\uFEFFa: 1", `{a: "1"}`},
		{"crlf", "a: 1\r\nb: 2\r\n", `{a: "1", b: "2"}`},
		{"flat mapping", "a: 1\nb: two\nc: true", `{a: "1", b: "two", c: "true"}`},
		{"null values", "a:\nb:   # comment\n", `{a: ~, b: ~}`},
		{"nested mapping", "server:\n  port: 8080\n  tls:\n    mode: off\nlog: json",
			`{server: {port: "8080", tls: {mode: "off"}}, log: "json"}`},
		{"indented root", "  a: 1\n  b: 2", `{a: "1", b: "2"}`},
		{"comments", "a: 1 # one\n# full line\nb: x#y", `{a: "1", b: "x#y"}`},
		{"plain keeps inner text", "url: postgres://u@h:5432/db?x=1", `{url: "postgres://u@h:5432/db?x=1"}`},
		{"plain with quotes inside", "a: it's \"ok\"", `{a: "it's \"ok\""}`},
		{"keys with dashes and dots", "max-conns: 10\na.b: c", `{max-conns: "10", a.b: "c"}`},
		{"no yaml 1.1 typing", "a: no\nb: 0755\nc: ~\nd: null", `{a: "no", b: "0755", c: "~", d: "null"}`},
		{"sequence", "- a\n- b", `["a", "b"]`},
		{"sequence under key, indented", "l:\n  - a\n  - b", `{l: ["a", "b"]}`},
		{"sequence under key, same indent", "l:\n- a\n- b\nm: 1", `{l: ["a", "b"], m: "1"}`},
		{"sequence of mappings", "- name: a\n  port: 1\n- name: b",
			`[{name: "a", port: "1"}, {name: "b"}]`},
		{"nested sequences", "- - a\n  - b\n- c", `[["a", "b"], "c"]`},
		{"sequence item block", "-\n  a: 1\n-", `[{a: "1"}, ~]`},
		{"double quoted", `a: "x # not a comment"`, `{a: "x # not a comment"}`},
		{"double quoted escapes", `a: "t\tn\nq\"b\\s\/u\u00e9U\U0001F600x\x41z\0"`,
			`{a: "t\tn\nq\"b\\s/uéU😀xAz\x00"}`},
		{"single quoted", `a: 'it''s # here'`, `{a: "it's # here"}`},
		{"quoted keys", `"a b": 1` + "\n'c:d': 2", `{a b: "1", c:d: "2"}`},
		{"quoted empty", `a: ""`, `{a: ""}`},
		{"flow sequence", "a: [x, 'y', \"z\", [1, 2], {k: v}]",
			`{a: ["x", "y", "z", ["1", "2"], {k: "v"}]}`},
		{"flow trailing comma and empty", "a: [x,]\nb: []\nc: {}", `{a: ["x"], b: [], c: {}}`},
		{"flow mapping", "a: {x: 1, 'y': two}", `{a: {x: "1", y: "two"}}`},
		{"flow mapping null", "a: {x: 1, z: }", `{a: {x: "1", z: ~}}`},
		{"flow plain with colon", "a: [http://x, a:b]", `{a: ["http://x", "a:b"]}`},
		{"sequence in sequence item flow", "- [a, b]\n- {c: d}", `[["a", "b"], {c: "d"}]`},
		{"tab after colon", "a:\tb", `{a: "b"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := Parse([]byte(tt.src))
			if err != nil {
				t.Fatalf("Parse(%q): %v", tt.src, err)
			}
			if got := dump(n); got != tt.want {
				t.Fatalf("Parse(%q)\n got  %s\n want %s", tt.src, got, tt.want)
			}
		})
	}
}

func TestParseInvalid(t *testing.T) {
	tests := []struct {
		name, src string
		line, col int
		msg       string
	}{
		{"anchor", "a: &x 1", 1, 4, "anchors"},
		{"alias", "a: *x", 1, 4, "aliases"},
		{"tag", "a: !!str 1", 1, 4, "tags"},
		{"block literal", "a: |\n  x", 1, 4, "block scalars"},
		{"block folded", "a: >\n  x", 1, 4, "block scalars"},
		{"merge key", "<<: x", 1, 1, "merge keys"},
		{"complex key", "? a\n: b", 1, 1, "expected a mapping key"},
		{"anchor key", "&a k: v", 1, 1, "anchors"},
		{"multi documents", "a: 1\n---\nb: 2", 2, 1, "multiple documents"},
		{"document end", "a: 1\n...", 2, 1, "document end"},
		{"directive", "%YAML 1.2\na: 1", 1, 1, "directives"},
		{"tab indentation", "a:\n\tb: 1", 2, 1, "tabs"},
		{"duplicate key", "a: 1\nb: 2\na: 3", 3, 1, `duplicate key "a"`},
		{"duplicate flow key", "a: {x: 1, x: 2}", 1, 11, `duplicate key "x"`},
		{"bad indentation", "a:\n    b: 1\n  c: 2", 3, 3, "unexpected indentation"},
		{"dedent below root", "  a: 1\nb: 2", 2, 1, "unexpected content"},
		{"scalar root", "hello", 1, 1, "expected a mapping key"},
		{"nested mapping value", "a: b: c", 1, 5, "mapping values are not allowed"},
		{"value ending with colon", "a: b:", 1, 5, "mapping values are not allowed"},
		{"sequence in mapping value", "a: - b", 1, 4, "sequence item"},
		{"mixing map and sequence", "a: 1\n- b", 2, 1, "found a sequence item"},
		{"multi-line plain", "a:\n  b\n  c", 2, 3, "expected a mapping key"},
		{"unterminated double", `a: "x`, 1, 4, "unterminated double-quoted"},
		{"unterminated single", "a: 'x", 1, 4, "unterminated single-quoted"},
		{"multi-line quoted", "a: \"x\n  y\"", 1, 4, "unterminated"},
		{"bad escape", `a: "\q"`, 1, 5, `unknown escape sequence \q`},
		{"bad unicode escape", `a: "\uZZZZ"`, 1, 5, "invalid escape"},
		{"surrogate escape", `a: "\uD800"`, 1, 5, "invalid escape"},
		{"short escape", `a: "\u12"`, 1, 5, "short escape"},
		{"garbage after quoted", `a: "x" y`, 1, 8, "unexpected content after the value"},
		{"unterminated flow", "a: [x, y", 1, 9, "unterminated flow sequence"},
		{"flow plain with spaces, unterminated", "a: [x y z", 1, 10, "unterminated flow sequence"},
		{"flow missing comma", `a: ["x" y]`, 1, 9, "expected ',' or ']'"},
		{"flow bad separator", "a: [x}", 1, 6, "expected ',' or ']'"},
		{"flow empty item", "a: [,]", 1, 5, "expected a value"},
		{"flow key without value", "a: {x: 1, u}", 1, 12, "expected ':'"},
		{"flow anchor", "a: [&x 1]", 1, 5, "anchors"},
		{"control character", "a: x\x01", 1, 5, "control character"},
		{"invalid utf8", "a: \xff", 1, 1, "invalid UTF-8"},
		{"reserved indicator", "a: @x", 1, 4, "cannot start with"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := Parse([]byte(tt.src))
			if err == nil {
				t.Fatalf("Parse(%q) = %s, want error", tt.src, dump(n))
			}
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("error %v is not *Error", err)
			}
			if e.Line != tt.line || e.Col != tt.col || !strings.Contains(e.Msg, tt.msg) {
				t.Fatalf("Parse(%q) error = %v, want line %d, col %d, containing %q",
					tt.src, err, tt.line, tt.col, tt.msg)
			}
		})
	}
}

func TestPositions(t *testing.T) {
	src := "server:\n  port: 8080\n  hosts:\n    - a\n    - name: b\nflow: [x, {k: v}]"
	n, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	server := n.Pairs[0]
	if server.Line != 1 || server.Col != 1 {
		t.Errorf("server key at %d:%d, want 1:1", server.Line, server.Col)
	}
	port := server.Value.Pairs[0]
	if port.Line != 2 || port.Col != 3 || port.Value.Line != 2 || port.Value.Col != 9 {
		t.Errorf("port at %d:%d value %d:%d, want 2:3 value 2:9",
			port.Line, port.Col, port.Value.Line, port.Value.Col)
	}
	hosts := server.Value.Pairs[1].Value
	if a := hosts.Items[0]; a.Line != 4 || a.Col != 7 {
		t.Errorf("item a at %d:%d, want 4:7", a.Line, a.Col)
	}
	if b := hosts.Items[1].Pairs[0]; b.Line != 5 || b.Col != 7 || b.Value.Col != 13 {
		t.Errorf("name: b at %d:%d value col %d, want 5:7 value col 13", b.Line, b.Col, b.Value.Col)
	}
	flow := n.Pairs[1].Value
	if flow.Col != 7 || flow.Items[0].Col != 8 {
		t.Errorf("flow at col %d, x at col %d, want 7 and 8", flow.Col, flow.Items[0].Col)
	}
	if k := flow.Items[1].Pairs[0]; k.Line != 6 || k.Col != 12 || k.Value.Col != 15 {
		t.Errorf("k at %d:%d value col %d, want 6:12 value col 15", k.Line, k.Col, k.Value.Col)
	}
}

func TestDepthLimit(t *testing.T) {
	deep := strings.Repeat("- ", maxDepth+1) + "x"
	if _, err := Parse([]byte(deep)); err == nil || !strings.Contains(err.Error(), "nesting") {
		t.Fatalf("block nesting: err = %v, want nesting error", err)
	}
	flow := "a: " + strings.Repeat("[", maxDepth+1) + strings.Repeat("]", maxDepth+1)
	if _, err := Parse([]byte(flow)); err == nil || !strings.Contains(err.Error(), "nesting") {
		t.Fatalf("flow nesting: err = %v, want nesting error", err)
	}
	ok := strings.Repeat("- ", maxDepth-1) + "x"
	if _, err := Parse([]byte(ok)); err != nil {
		t.Fatalf("nesting within the limit: %v", err)
	}
}

// quote encodes s as a double-quoted scalar using only escapes the parser
// supports.
func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == 0x7f:
			b.WriteString(`\x`)
			b.WriteString(strconv.FormatInt(int64(r)+0x100, 16)[1:])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func FuzzParse(f *testing.F) {
	seeds := []string{
		"", "a: 1", "a:\n  b: [x, {y: z}]\n  c:\n  - 1\n  - k: v\n    l: w",
		"- - a\n  - b\n-\n  c: d", `a: "x\u00e9\n" # c`, "a: 'it''s'",
		"---\na: [1, 2,]", "a: &x 1", "a: |\n x", "\t- x", "a: {x: , y: [z]}",
	}
	for _, s := range seeds {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		n, err := Parse(src)
		if err != nil {
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("error %v is not *Error", err)
			}
			lines := strings.Count(string(src), "\n") + 1
			if e.Line < 1 || e.Line > lines || e.Col < 1 {
				t.Fatalf("error position %d:%d out of range (%d lines)", e.Line, e.Col, lines)
			}
			return
		}
		if n == nil {
			t.Fatal("nil node without error")
		}
		check(t, n)
	})
}

// check verifies invariants of a parsed tree.
func check(t *testing.T, n *Node) {
	t.Helper()
	if n.Line < 1 || n.Col < 1 {
		t.Fatalf("node %s at %d:%d", n.Kind, n.Line, n.Col)
	}
	if !utf8.ValidString(n.Value) {
		t.Fatalf("invalid UTF-8 value %q", n.Value)
	}
	seen := map[string]bool{}
	for _, p := range n.Pairs {
		if seen[p.Key] {
			t.Fatalf("duplicate key %q accepted", p.Key)
		}
		seen[p.Key] = true
		check(t, p.Value)
	}
	for _, it := range n.Items {
		check(t, it)
	}
}

func FuzzQuotedRoundTrip(f *testing.F) {
	for _, s := range []string{"", "plain", "a \"quoted\" \\ value", "tab\there", "é😀", "#not a comment", "\x00\x1f"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			t.Skip()
		}
		n, err := Parse([]byte("key: " + quote(s)))
		if err != nil {
			t.Fatalf("Parse(key: %s): %v", quote(s), err)
		}
		if got := n.Pairs[0].Value.Value; got != s {
			t.Fatalf("round trip of %q gave %q", s, got)
		}
	})
}
