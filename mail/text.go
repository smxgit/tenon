package mail

import (
	"html"
	"strings"
)

// textFromHTML derives the text part of a message from its HTML: the text
// of the page, paragraphs separated by a blank line, and each link
// followed by its address.
func textFromHTML(s string) string {
	var o textOut
	var href string
	var linkText strings.Builder
	inLink := false
	for len(s) > 0 {
		i := strings.IndexByte(s, '<')
		if i < 0 {
			i = len(s)
		}
		if i > 0 {
			t := html.UnescapeString(s[:i])
			o.text(t)
			if inLink {
				linkText.WriteString(t)
			}
			s = s[i:]
			continue
		}
		if strings.HasPrefix(s, "<!--") {
			end := strings.Index(s[4:], "-->")
			if end < 0 {
				break
			}
			s = s[4+end+3:]
			continue
		}
		tag, rest := readTag(s)
		s = rest
		name, closing := tagName(tag)
		switch name {
		case "script", "style", "head", "title":
			if !closing {
				s = skipUntilClose(s, name)
			}
		case "br":
			o.brk(1)
		case "td", "th":
			o.space = true
		case "a":
			if !closing {
				inLink, href = true, attr(tag, "href")
				linkText.Reset()
			} else if inLink {
				inLink = false
				text := strings.TrimSpace(linkText.String())
				if href != "" && text != href && !strings.HasPrefix(href, "#") {
					o.text(" (" + href + ")")
				}
			}
		case "p", "div", "tr", "table", "h1", "h2", "h3", "h4", "h5", "h6", "li", "ul", "ol", "blockquote", "section", "header", "footer", "hr":
			o.brk(2)
		}
	}
	return o.b.String()
}

// textOut collects text, collapsing white space and line breaks.
type textOut struct {
	b       strings.Builder
	pending int // line breaks due before the next text: 0, 1 or 2
	space   bool
}

func (o *textOut) text(s string) {
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' {
			o.space = true
			continue
		}
		if o.b.Len() > 0 {
			switch {
			case o.pending > 0:
				o.b.WriteString(strings.Repeat("\n", o.pending))
			case o.space:
				o.b.WriteByte(' ')
			}
		}
		o.pending, o.space = 0, false
		o.b.WriteRune(r)
	}
}

func (o *textOut) brk(n int) {
	o.pending = max(o.pending, n)
	o.space = false
}

// readTag returns the tag at the start of s, quotes respected, and what
// follows it.
func readTag(s string) (tag, rest string) {
	var quote byte
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '>':
			return s[:i+1], s[i+1:]
		}
	}
	return s, ""
}

// tagName returns the lower-case name of a tag and whether it closes one.
func tagName(tag string) (string, bool) {
	t := strings.TrimPrefix(tag, "<")
	closing := strings.HasPrefix(t, "/")
	t = strings.TrimPrefix(t, "/")
	end := strings.IndexFunc(t, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')
	})
	if end < 0 {
		end = len(t)
	}
	return strings.ToLower(t[:end]), closing
}

// skipUntilClose skips past the closing tag of name, or to the end.
func skipUntilClose(s, name string) string {
	for i := 0; ; {
		j := strings.Index(s[i:], "</")
		if j < 0 {
			return ""
		}
		i += j
		if end := i + 2 + len(name); end <= len(s) && asciiLower(s[i+2:end]) == name {
			_, rest := readTag(s[i:])
			return rest
		}
		i += 2
	}
}

// attr returns the value of an attribute of a tag, "" if absent.
func attr(tag, name string) string {
	lower := asciiLower(tag)
	for from := 0; ; {
		i := strings.Index(lower[from:], name)
		if i < 0 {
			return ""
		}
		i += from
		from = i + len(name)
		if i == 0 || !strings.ContainsRune(" \t\n\r\"'", rune(lower[i-1])) {
			continue
		}
		rest := strings.TrimLeft(tag[from:], " \t\n\r")
		if !strings.HasPrefix(rest, "=") {
			continue
		}
		rest = strings.TrimLeft(rest[1:], " \t\n\r")
		if rest == "" {
			return ""
		}
		if q := rest[0]; q == '"' || q == '\'' {
			if end := strings.IndexByte(rest[1:], q); end >= 0 {
				return html.UnescapeString(rest[1 : 1+end])
			}
			return ""
		}
		end := strings.IndexAny(rest, " \t\n\r>")
		if end < 0 {
			end = len(rest)
		}
		return html.UnescapeString(rest[:end])
	}
}

// asciiLower lowers ASCII letters only, so that byte offsets in the result
// are offsets in s: strings.ToLower changes the length of invalid UTF-8.
func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}
