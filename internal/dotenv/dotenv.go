// Package dotenv parses .env files.
//
// Each non-blank line is KEY=value, optionally prefixed with "export ".
// Keys match [A-Za-z_][A-Za-z0-9_]*. Values are unquoted (trimmed, ending at
// a " #" comment), single-quoted (literal) or double-quoted (with escapes).
// Quoted values may span several lines, for PEM keys for instance.
//
// Nothing is executed or expanded: "${VAR}" and "$(cmd)" stay as text.
// Interpolation is the configuration layer's job.
package dotenv

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Entry is one KEY=value assignment.
type Entry struct {
	Key   string
	Value string
	// Line is the 1-based line where the assignment starts.
	Line int
}

// Error is a syntax error at a line of the file.
type Error struct {
	Line int
	Msg  string
}

// Error formats the error as "line L: message".
func (e *Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

// Parse parses src and returns the assignments in file order. A key assigned
// twice is an error.
func Parse(src []byte) ([]Entry, error) {
	if !utf8.Valid(src) {
		return nil, &Error{Line: 1, Msg: "invalid UTF-8"}
	}
	s := strings.TrimPrefix(string(src), "\uFEFF")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	p := &parser{s: s, line: 1}
	var out []Entry
	seen := make(map[string]int)
	for {
		e, ok, err := p.next()
		if err != nil {
			return nil, err
		}
		if !ok {
			return out, nil
		}
		if first, dup := seen[e.Key]; dup {
			return nil, &Error{Line: e.Line, Msg: fmt.Sprintf("duplicate key %s (first set on line %d)", e.Key, first)}
		}
		seen[e.Key] = e.Line
		out = append(out, e)
	}
}

type parser struct {
	s    string
	i    int
	line int
}

func (p *parser) errf(format string, args ...any) *Error {
	return &Error{Line: p.line, Msg: fmt.Sprintf(format, args...)}
}

func (p *parser) skipBlank() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

// endLine accepts blanks and an optional comment, then a newline or the end.
func (p *parser) endLine() *Error {
	p.skipBlank()
	if p.i < len(p.s) && p.s[p.i] == '#' {
		for p.i < len(p.s) && p.s[p.i] != '\n' {
			p.i++
		}
	}
	if p.i == len(p.s) {
		return nil
	}
	if p.s[p.i] != '\n' {
		return p.errf("unexpected %q after the value", p.s[p.i])
	}
	p.i++
	p.line++
	return nil
}

// next returns the next assignment, skipping blank and comment lines.
func (p *parser) next() (Entry, bool, error) {
	for {
		p.skipBlank()
		if p.i == len(p.s) {
			return Entry{}, false, nil
		}
		switch p.s[p.i] {
		case '\n':
			p.i++
			p.line++
			continue
		case '#':
			if err := p.endLine(); err != nil {
				return Entry{}, false, err
			}
			continue
		}
		break
	}

	start := p.line
	if strings.HasPrefix(p.s[p.i:], "export") {
		rest := p.s[p.i+len("export"):]
		if rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			p.i += len("export")
			p.skipBlank()
		}
	}
	key := p.key()
	if key == "" {
		return Entry{}, false, p.errf("expected KEY=value")
	}
	p.skipBlank()
	if p.i == len(p.s) || p.s[p.i] != '=' {
		return Entry{}, false, p.errf("expected '=' after %s", key)
	}
	p.i++
	p.skipBlank()

	var value string
	var err *Error
	switch {
	case p.i < len(p.s) && p.s[p.i] == '\'':
		value, err = p.single()
	case p.i < len(p.s) && p.s[p.i] == '"':
		value, err = p.double()
	default:
		value, err = p.unquoted()
	}
	if err != nil {
		return Entry{}, false, err
	}
	if err := p.endLine(); err != nil {
		return Entry{}, false, err
	}
	if strings.IndexByte(value, 0) >= 0 {
		return Entry{}, false, &Error{Line: start, Msg: fmt.Sprintf("NUL byte in the value of %s", key)}
	}
	return Entry{Key: key, Value: value, Line: start}, true, nil
}

func (p *parser) key() string {
	start := p.i
	for p.i < len(p.s) {
		c := p.s[p.i]
		letter := c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		digit := c >= '0' && c <= '9'
		if !letter && !(digit && p.i > start) {
			break
		}
		p.i++
	}
	return p.s[start:p.i]
}

// unquoted reads up to the end of the line or a '#' preceded by a blank.
func (p *parser) unquoted() (string, *Error) {
	start := p.i
	for p.i < len(p.s) && p.s[p.i] != '\n' {
		if p.s[p.i] == '#' && p.i > start && (p.s[p.i-1] == ' ' || p.s[p.i-1] == '\t') {
			break
		}
		p.i++
	}
	return strings.TrimRight(p.s[start:p.i], " \t"), nil
}

func (p *parser) single() (string, *Error) {
	start := p.line
	p.i++
	end := strings.IndexByte(p.s[p.i:], '\'')
	if end < 0 {
		return "", &Error{Line: start, Msg: "unterminated single-quoted value"}
	}
	v := p.s[p.i : p.i+end]
	p.line += strings.Count(v, "\n")
	p.i += end + 1
	return v, nil
}

func (p *parser) double() (string, *Error) {
	start := p.line
	p.i++
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch c {
		case '"':
			p.i++
			return b.String(), nil
		case '\n':
			p.line++
			b.WriteByte(c)
			p.i++
		case '\\':
			if p.i+1 >= len(p.s) {
				return "", &Error{Line: start, Msg: "unterminated double-quoted value"}
			}
			e := p.s[p.i+1]
			p.i += 2
			switch e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case '"', '\\', '$', '`':
				b.WriteByte(e)
			case '\n':
				// Line continuation.
				p.line++
			default:
				return "", p.errf("unknown escape sequence \\%c", e)
			}
		default:
			b.WriteByte(c)
			p.i++
		}
	}
	return "", &Error{Line: start, Msg: "unterminated double-quoted value"}
}
