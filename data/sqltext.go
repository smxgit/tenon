package data

import (
	"strconv"
	"strings"
)

// lexer walks SQL text and reports the bytes that are code: outside
// string literals, quoted identifiers and comments. mysql enables
// backslash escapes in strings and # comments; postgres enables dollar
// quotes ($tag$...$tag$).
type lexer struct {
	mysql, postgres bool
}

// next returns the index after the token that starts at i, and whether
// that token is code (a single byte of SQL proper).
func (l lexer) next(q string, i int) (int, bool) {
	c := q[i]
	switch {
	case c == '\'' || c == '"' || c == '`' && l.mysql:
		for j := i + 1; j < len(q); j++ {
			switch {
			case q[j] == '\\' && l.mysql && c != '`':
				j++
			case q[j] == c:
				if j+1 < len(q) && q[j+1] == c {
					j++ // doubled quote
					continue
				}
				return j + 1, false
			}
		}
		return len(q), false
	case c == '-' && strings.HasPrefix(q[i:], "--"), c == '#' && l.mysql:
		if j := strings.IndexByte(q[i:], '\n'); j >= 0 {
			return i + j + 1, false
		}
		return len(q), false
	case c == '/' && strings.HasPrefix(q[i:], "/*"):
		if j := strings.Index(q[i+2:], "*/"); j >= 0 {
			return i + 2 + j + 2, false
		}
		return len(q), false
	case c == '$' && l.postgres:
		// $tag$ or $$, where tag is an identifier: not $1.
		j := i + 1
		for j < len(q) && (q[j] == '_' || isLetter(q[j]) || j > i+1 && isDigit(q[j])) {
			j++
		}
		if j < len(q) && q[j] == '$' {
			tag := q[i : j+1]
			if k := strings.Index(q[j+1:], tag); k >= 0 {
				return j + 1 + k + len(tag), false
			}
			return len(q), false
		}
	}
	return i + 1, true
}

func isLetter(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' || c >= 0x80 }
func isDigit(c byte) bool  { return c >= '0' && c <= '9' }

// rebind rewrites the ? placeholders of q as $1, $2...: ?? stands for a
// literal ? (the jsonb operator of PostgreSQL).
func (l lexer) rebind(q string) string {
	if !strings.Contains(q, "?") {
		return q
	}
	var b strings.Builder
	b.Grow(len(q) + 8)
	n := 0
	for i := 0; i < len(q); {
		j, code := l.next(q, i)
		if code && q[i] == '?' {
			if j < len(q) && q[j] == '?' {
				b.WriteByte('?')
				i = j + 1
				continue
			}
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
		} else {
			b.WriteString(q[i:j])
		}
		i = j
	}
	return b.String()
}

// split cuts a script into statements at the semicolons that are code,
// dropping those with nothing but blanks and comments.
func (l lexer) split(script string) []string {
	var out []string
	start, hasCode := 0, false
	for i := 0; i < len(script); {
		j, code := l.next(script, i)
		switch {
		case code && script[i] == ';':
			if hasCode {
				out = append(out, strings.TrimSpace(script[start:i]))
			}
			start, hasCode = j, false
		case code && !isSpace(script[i]):
			hasCode = true
		case !code && (script[i] == '\'' || script[i] == '"' || script[i] == '`' || script[i] == '$'):
			hasCode = true // a literal is part of a statement
		}
		i = j
	}
	if hasCode {
		out = append(out, strings.TrimSpace(script[start:]))
	}
	return out
}

func isSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}
