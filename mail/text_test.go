package mail

import (
	"encoding/base64"
	"strings"
	"testing"
	"unicode/utf8"
)

func decodeBase64(t *testing.T, enc []byte) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(enc), "\r\n", ""))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTextFromHTML(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"<p>Hello <b>Zoë</b></p><p>Bye</p>", "Hello Zoë\n\nBye"},
		{`<a href="https://x.test/c">Confirm</a>`, "Confirm (https://x.test/c)"},
		{`<a href="https://x.test/c">https://x.test/c</a>`, "https://x.test/c"},
		{"<head><title>T</title><style>p{color:red}</style></head><body><!-- note --><p>Body</p></body>", "Body"},
		{"Fish &amp; chips&nbsp;!", "Fish & chips !"},
		{"one<br>two<br/>three", "one\ntwo\nthree"},
		{"<table><tr><td>a</td><td>b</td></tr><tr><td>c</td></tr></table>", "a b\n\nc"},
		{"  lots   of \n\t space  ", "lots of space"},
		{"<script>alert(1)</script>ok", "ok"},
		{"<h1>Title</h1><ul><li>one</li><li>two</li></ul>", "Title\n\none\n\ntwo"},
	} {
		if got := textFromHTML(c.in); got != c.want {
			t.Errorf("textFromHTML(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func FuzzTextFromHTML(f *testing.F) {
	for _, s := range []string{"<p>a</p>", "<a href=x>y</a>", "<", "<!--", "<script>", "&amp", "<a href='q'>"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := textFromHTML(s)
		if utf8.ValidString(s) && !utf8.ValidString(out) {
			t.Errorf("invalid UTF-8 out of %q", s)
		}
		if strings.Contains(out, "\n\n\n") {
			t.Errorf("more than one blank line in %q", out)
		}
	})
}
