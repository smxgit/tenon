// Package yaml parses a strict subset of YAML for configuration files.
//
// Supported: block mappings and sequences, plain, single-quoted and
// double-quoted scalars, one-line flow collections ([a, b] and {k: v}) and
// comments. A single leading "---" marker is accepted.
//
// Rejected with an error that gives line and column: anchors and aliases,
// tags, block scalars (| and >), multi-line scalars, multiple documents,
// directives, complex and merge keys, duplicate keys and tabs in indentation.
//
// Scalars are returned as strings. Typing is the caller's job, which avoids
// the YAML 1.1 surprises where "no" or "0755" change meaning.
package yaml

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is the kind of a [Node].
type Kind uint8

// Node kinds.
const (
	// Null is an empty value, as in "key:" with nothing after it.
	Null Kind = iota
	// Scalar is a string value.
	Scalar
	// Mapping is an ordered list of key/value pairs.
	Mapping
	// Sequence is an ordered list of values.
	Sequence
)

// String returns the kind's name.
func (k Kind) String() string {
	switch k {
	case Null:
		return "null"
	case Scalar:
		return "scalar"
	case Mapping:
		return "mapping"
	case Sequence:
		return "sequence"
	}
	return "Kind(" + strconv.Itoa(int(k)) + ")"
}

// Node is a parsed YAML value.
type Node struct {
	Kind Kind
	// Value holds the text of a Scalar.
	Value string
	// Pairs holds the entries of a Mapping, in source order.
	Pairs []Pair
	// Items holds the entries of a Sequence, in source order.
	Items []*Node
	// Line and Col give the 1-based position of the value in the source.
	// Col counts bytes.
	Line, Col int
}

// Pair is one entry of a mapping.
type Pair struct {
	Key string
	// Line and Col give the 1-based position of the key.
	Line, Col int
	Value     *Node
}

// Error is a syntax error at a position in the source.
type Error struct {
	Line, Col int
	Msg       string
}

// Error formats the error as "line L, col C: message".
func (e *Error) Error() string {
	return fmt.Sprintf("line %d, col %d: %s", e.Line, e.Col, e.Msg)
}

// maxDepth bounds nesting, so hostile input cannot exhaust the stack.
const maxDepth = 64

// line is a significant source line: comment removed, trailing blanks
// trimmed, indentation measured.
type line struct {
	num    int    // 1-based line number
	indent int    // column offset of text (0-based)
	text   string // never empty
}

// Parse parses src. An empty document (only blanks and comments) returns a
// Null node.
func Parse(src []byte) (*Node, error) {
	if !utf8.Valid(src) {
		return nil, &Error{Line: 1, Col: 1, Msg: "invalid UTF-8"}
	}
	src = bytes.TrimPrefix(src, []byte{0xEF, 0xBB, 0xBF})
	lines, err := split(string(src))
	if err != nil {
		return nil, err
	}
	if len(lines) == 0 {
		return &Node{Kind: Null, Line: 1, Col: 1}, nil
	}
	p := &parser{lines: lines}
	root, err := p.block(lines[0].indent)
	if err != nil {
		return nil, err
	}
	if p.pos < len(p.lines) {
		l := p.lines[p.pos]
		return nil, l.errAt(0, "unexpected content: check the indentation")
	}
	return root, nil
}

// split turns src into significant lines and rejects what the subset does
// not support at line level.
func split(src string) ([]line, error) {
	var out []line
	for i, raw := range strings.Split(src, "\n") {
		num := i + 1
		raw = strings.TrimSuffix(raw, "\r")
		for j, r := range raw {
			if (r < 0x20 && r != '\t') || r == 0x7f {
				return nil, &Error{Line: num, Col: j + 1, Msg: "control character not allowed"}
			}
		}
		indent := 0
		for indent < len(raw) && raw[indent] == ' ' {
			indent++
		}
		rest := raw[indent:]
		text := strings.TrimRight(stripComment(rest), " \t")
		if text == "" {
			continue
		}
		if rest[0] == '\t' {
			return nil, &Error{Line: num, Col: indent + 1, Msg: "tabs are not allowed in indentation"}
		}
		if indent == 0 {
			switch {
			case text == "---" || strings.HasPrefix(text, "--- "):
				if len(out) > 0 {
					return nil, &Error{Line: num, Col: 1, Msg: "multiple documents are not supported"}
				}
				if text != "---" {
					return nil, &Error{Line: num, Col: 5, Msg: "content after the document marker is not supported"}
				}
				continue
			case text == "...":
				return nil, &Error{Line: num, Col: 1, Msg: "document end marker is not supported"}
			case text[0] == '%':
				return nil, &Error{Line: num, Col: 1, Msg: "directives are not supported"}
			}
		}
		out = append(out, line{num: num, indent: indent, text: text})
	}
	return out, nil
}

// stripComment removes a comment: a '#' at the start or after a blank,
// outside quotes. Quotes only open at the start of a token.
func stripComment(s string) string {
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inDouble:
			if c == '\\' {
				i++
			} else if c == '"' {
				inDouble = false
			}
		case inSingle:
			if c == '\'' {
				if i+1 < len(s) && s[i+1] == '\'' {
					i++
				} else {
					inSingle = false
				}
			}
		case c == '#' && (i == 0 || isBlank(s[i-1])):
			return s[:i]
		case (c == '"' || c == '\'') && tokenStart(s, i):
			inDouble = c == '"'
			inSingle = c == '\''
		}
	}
	return s
}

func tokenStart(s string, i int) bool {
	if i == 0 {
		return true
	}
	switch s[i-1] {
	case ' ', '\t', '[', '{', ',', ':':
		return true
	}
	return false
}

func isBlank(c byte) bool { return c == ' ' || c == '\t' }

func (l line) errAt(off int, format string, args ...any) *Error {
	return &Error{Line: l.num, Col: l.indent + off + 1, Msg: fmt.Sprintf(format, args...)}
}

type parser struct {
	lines []line
	pos   int
	depth int
}

// block parses the mapping or sequence that starts at the current line.
func (p *parser) block(indent int) (*Node, error) {
	l := p.lines[p.pos]
	if p.depth >= maxDepth {
		return nil, l.errAt(0, "nesting deeper than %d levels", maxDepth)
	}
	p.depth++
	defer func() { p.depth-- }()

	if isSeqItem(l.text) {
		return p.sequence(indent)
	}
	if _, ok := keyEnd(l.text); ok {
		return p.mapping(indent)
	}
	return nil, l.errAt(0, "expected a mapping key or a sequence item")
}

func isSeqItem(t string) bool {
	return t == "-" || (len(t) > 1 && t[0] == '-' && isBlank(t[1]))
}

// keyEnd reports the offset of the ':' that ends a mapping key in t, if t
// looks like a mapping entry. It does not validate the key.
func keyEnd(t string) (int, bool) {
	if t == "" {
		return 0, false
	}
	switch t[0] {
	case '"', '\'':
		var end int
		var err *offErr
		if t[0] == '"' {
			_, end, err = parseDouble(t, 0)
		} else {
			_, end, err = parseSingle(t, 0)
		}
		if err != nil {
			return 0, false
		}
		for end < len(t) && isBlank(t[end]) {
			end++
		}
		if end < len(t) && t[end] == ':' && (end+1 == len(t) || isBlank(t[end+1])) {
			return end, true
		}
		return 0, false
	case '[', '{':
		return 0, false
	}
	for i := 0; i < len(t); i++ {
		if t[i] == ':' && (i+1 == len(t) || isBlank(t[i+1])) {
			return i, true
		}
	}
	return 0, false
}

// parseKey validates and decodes the key of a mapping entry. It returns the
// key and the offset just after the ':'.
func parseKey(l line) (string, int, error) {
	t := l.text
	colon, ok := keyEnd(t)
	if !ok {
		return "", 0, l.errAt(0, "expected a mapping key")
	}
	var key string
	switch t[0] {
	case '"':
		k, _, _ := parseDouble(t, 0)
		key = k
	case '\'':
		k, _, _ := parseSingle(t, 0)
		key = k
	default:
		key = strings.TrimRight(t[:colon], " \t")
		if err := checkPlainStart(key); err != "" {
			return "", 0, l.errAt(0, "%s", err)
		}
		if key == "<<" {
			return "", 0, l.errAt(0, "merge keys are not supported")
		}
	}
	return key, colon + 1, nil
}

// checkPlainStart rejects plain scalars that start with a YAML indicator the
// subset does not support. It returns an empty string when s is acceptable.
func checkPlainStart(s string) string {
	if s == "" {
		return "empty key"
	}
	switch s[0] {
	case '&':
		return "anchors are not supported"
	case '*':
		return "aliases are not supported"
	case '!':
		return "tags are not supported"
	case '|', '>':
		return "block scalars are not supported"
	case '?':
		return "complex keys are not supported"
	case '%', '@', '`':
		return fmt.Sprintf("a plain scalar cannot start with %q", s[0])
	case '[', '{', ']', '}', ',':
		return fmt.Sprintf("unexpected %q", s[0])
	case '-':
		if isSeqItem(s) {
			return "a sequence item is not allowed here"
		}
	}
	return ""
}

func (p *parser) mapping(indent int) (*Node, error) {
	first := p.lines[p.pos]
	n := &Node{Kind: Mapping, Line: first.num, Col: indent + 1}
	seen := make(map[string]bool)
	for p.pos < len(p.lines) {
		l := p.lines[p.pos]
		if l.indent < indent {
			break
		}
		if l.indent > indent {
			return nil, l.errAt(0, "unexpected indentation")
		}
		if isSeqItem(l.text) {
			return nil, l.errAt(0, "expected a mapping key, found a sequence item")
		}
		key, after, err := parseKey(l)
		if err != nil {
			return nil, err
		}
		if seen[key] {
			return nil, l.errAt(0, "duplicate key %q", key)
		}
		seen[key] = true
		p.pos++

		off := after
		for off < len(l.text) && isBlank(l.text[off]) {
			off++
		}
		var v *Node
		if off == len(l.text) {
			v, err = p.child(indent, l, after, true)
		} else {
			v, err = inlineValue(l, off, p.depth)
		}
		if err != nil {
			return nil, err
		}
		n.Pairs = append(n.Pairs, Pair{Key: key, Line: l.num, Col: l.indent + 1, Value: v})
	}
	return n, nil
}

func (p *parser) sequence(indent int) (*Node, error) {
	first := p.lines[p.pos]
	n := &Node{Kind: Sequence, Line: first.num, Col: indent + 1}
	for p.pos < len(p.lines) {
		l := &p.lines[p.pos]
		if l.indent < indent || (l.indent == indent && !isSeqItem(l.text)) {
			break
		}
		if l.indent > indent {
			return nil, l.errAt(0, "unexpected indentation")
		}
		off := 1
		for off < len(l.text) && isBlank(l.text[off]) {
			off++
		}
		rest := l.text[off:]
		var v *Node
		var err error
		switch {
		case rest == "":
			p.pos++
			v, err = p.child(indent, *l, 1, false)
		case isSeqItem(rest) || isMapEntry(rest):
			// "- key: value" or "- - x": the item content is a block that
			// starts at its own column. Rewrite the line and parse it again.
			if strings.IndexByte(l.text[:off], '\t') >= 0 {
				return nil, l.errAt(0, "tabs are not allowed in indentation")
			}
			l.indent += off
			l.text = rest
			v, err = p.block(l.indent)
		default:
			p.pos++
			v, err = inlineValue(*l, off, p.depth)
		}
		if err != nil {
			return nil, err
		}
		n.Items = append(n.Items, v)
	}
	return n, nil
}

func isMapEntry(t string) bool {
	_, ok := keyEnd(t)
	return ok
}

// child parses the block value of an entry whose inline value is empty: a
// deeper block, a sequence at the same indentation (mappings only), or null.
func (p *parser) child(indent int, parent line, off int, sameIndentSeq bool) (*Node, error) {
	if p.pos < len(p.lines) {
		next := p.lines[p.pos]
		if next.indent > indent {
			return p.block(next.indent)
		}
		if sameIndentSeq && next.indent == indent && isSeqItem(next.text) {
			return p.block(indent)
		}
	}
	return &Node{Kind: Null, Line: parent.num, Col: parent.indent + off + 1}, nil
}

// inlineValue parses the value that follows a key or a "- " on the same line.
func inlineValue(l line, off, depth int) (*Node, error) {
	s := l.text[off:]
	switch s[0] {
	case '"', '\'', '[', '{':
		f := &flow{s: s, depth: depth}
		v, err := f.value()
		if err == nil {
			f.skipBlank()
			if f.i < len(s) {
				err = &offErr{f.i, "unexpected content after the value"}
			}
		}
		if err != nil {
			return nil, l.errAt(off+err.off, "%s", err.msg)
		}
		f.fix(v, l, off)
		return v, nil
	}
	if msg := checkPlainStart(s); msg != "" {
		return nil, l.errAt(off, "%s", msg)
	}
	if i := strings.Index(s, ": "); i >= 0 || strings.HasSuffix(s, ":") || strings.Contains(s, ":\t") {
		if i < 0 {
			i = strings.LastIndexByte(s, ':')
		}
		return nil, l.errAt(off+i, "mapping values are not allowed here; quote the value")
	}
	return &Node{Kind: Scalar, Value: s, Line: l.num, Col: l.indent + off + 1}, nil
}

// offErr is an error at a byte offset in a one-line value.
type offErr struct {
	off int
	msg string
}

// flow parses one-line flow collections and quoted scalars. Node positions
// are recorded as offsets in Col and turned into columns by fix.
type flow struct {
	s     string
	i     int
	depth int
}

func (f *flow) skipBlank() {
	for f.i < len(f.s) && isBlank(f.s[f.i]) {
		f.i++
	}
}

func (f *flow) value() (*Node, *offErr) {
	f.skipBlank()
	if f.i >= len(f.s) {
		return nil, &offErr{f.i, "expected a value"}
	}
	start := f.i
	switch f.s[f.i] {
	case '"':
		v, end, err := parseDouble(f.s, f.i)
		if err != nil {
			return nil, err
		}
		f.i = end
		return &Node{Kind: Scalar, Value: v, Col: start}, nil
	case '\'':
		v, end, err := parseSingle(f.s, f.i)
		if err != nil {
			return nil, err
		}
		f.i = end
		return &Node{Kind: Scalar, Value: v, Col: start}, nil
	case '[':
		return f.sequence()
	case '{':
		return f.mapping()
	}
	v := f.plain(false)
	if v == "" {
		return nil, &offErr{start, "expected a value"}
	}
	if msg := checkPlainStart(v); msg != "" {
		return nil, &offErr{start, msg}
	}
	return &Node{Kind: Scalar, Value: v, Col: start}, nil
}

// plain reads a plain scalar inside a flow collection. It stops at a flow
// indicator, or at a ':' followed by a blank or an indicator.
func (f *flow) plain(key bool) string {
	start := f.i
	for f.i < len(f.s) {
		c := f.s[f.i]
		if c == ',' || c == '[' || c == ']' || c == '{' || c == '}' {
			break
		}
		if c == ':' {
			next := byte(' ')
			if f.i+1 < len(f.s) {
				next = f.s[f.i+1]
			}
			if key || isBlank(next) || next == ',' || next == ']' || next == '}' {
				break
			}
		}
		f.i++
	}
	return strings.TrimRight(f.s[start:f.i], " \t")
}

func (f *flow) enter() *offErr {
	if f.depth >= maxDepth {
		return &offErr{f.i, fmt.Sprintf("nesting deeper than %d levels", maxDepth)}
	}
	f.depth++
	return nil
}

func (f *flow) sequence() (*Node, *offErr) {
	if err := f.enter(); err != nil {
		return nil, err
	}
	defer func() { f.depth-- }()
	n := &Node{Kind: Sequence, Col: f.i}
	f.i++ // '['
	for {
		f.skipBlank()
		if f.i < len(f.s) && f.s[f.i] == ']' {
			f.i++
			return n, nil
		}
		v, err := f.value()
		if err != nil {
			return nil, err
		}
		n.Items = append(n.Items, v)
		f.skipBlank()
		if f.i >= len(f.s) {
			return nil, &offErr{f.i, "unterminated flow sequence"}
		}
		switch f.s[f.i] {
		case ',':
			f.i++
		case ']':
			f.i++
			return n, nil
		default:
			return nil, &offErr{f.i, "expected ',' or ']'"}
		}
	}
}

func (f *flow) mapping() (*Node, *offErr) {
	if err := f.enter(); err != nil {
		return nil, err
	}
	defer func() { f.depth-- }()
	n := &Node{Kind: Mapping, Col: f.i}
	seen := make(map[string]bool)
	f.i++ // '{'
	for {
		f.skipBlank()
		if f.i >= len(f.s) {
			return nil, &offErr{f.i, "unterminated flow mapping"}
		}
		if f.s[f.i] == '}' {
			f.i++
			return n, nil
		}
		keyOff := f.i
		var key string
		switch f.s[f.i] {
		case '"':
			k, end, err := parseDouble(f.s, f.i)
			if err != nil {
				return nil, err
			}
			key, f.i = k, end
		case '\'':
			k, end, err := parseSingle(f.s, f.i)
			if err != nil {
				return nil, err
			}
			key, f.i = k, end
		default:
			key = f.plain(true)
			if msg := checkPlainStart(key); msg != "" {
				return nil, &offErr{keyOff, msg}
			}
		}
		if seen[key] {
			return nil, &offErr{keyOff, fmt.Sprintf("duplicate key %q", key)}
		}
		seen[key] = true
		f.skipBlank()
		if f.i >= len(f.s) || f.s[f.i] != ':' {
			return nil, &offErr{f.i, "expected ':' after the key"}
		}
		f.i++
		f.skipBlank()
		var v *Node
		if f.i < len(f.s) && (f.s[f.i] == ',' || f.s[f.i] == '}') {
			v = &Node{Kind: Null, Col: f.i}
		} else {
			var err *offErr
			if v, err = f.value(); err != nil {
				return nil, err
			}
		}
		n.Pairs = append(n.Pairs, Pair{Key: key, Col: keyOff, Value: v})
		f.skipBlank()
		if f.i >= len(f.s) {
			return nil, &offErr{f.i, "unterminated flow mapping"}
		}
		switch f.s[f.i] {
		case ',':
			f.i++
		case '}':
			f.i++
			return n, nil
		default:
			return nil, &offErr{f.i, "expected ',' or '}'"}
		}
	}
}

// fix turns the offsets recorded during flow parsing into line and column.
func (f *flow) fix(n *Node, l line, off int) {
	n.Line = l.num
	n.Col = l.indent + off + n.Col + 1
	for i := range n.Pairs {
		n.Pairs[i].Line = l.num
		n.Pairs[i].Col = l.indent + off + n.Pairs[i].Col + 1
		f.fix(n.Pairs[i].Value, l, off)
	}
	for _, it := range n.Items {
		f.fix(it, l, off)
	}
}

// parseDouble decodes the double-quoted scalar that starts at s[i]. It
// returns the value and the offset just after the closing quote.
func parseDouble(s string, i int) (string, int, *offErr) {
	start := i
	i++
	var b strings.Builder
	for i < len(s) {
		c := s[i]
		switch c {
		case '"':
			return b.String(), i + 1, nil
		case '\\':
			if i+1 >= len(s) {
				return "", 0, &offErr{i, "unterminated escape sequence"}
			}
			e := s[i+1]
			i += 2
			switch e {
			case '0':
				b.WriteByte(0)
			case 'b':
				b.WriteByte('\b')
			case 't':
				b.WriteByte('\t')
			case 'n':
				b.WriteByte('\n')
			case 'f':
				b.WriteByte('\f')
			case 'r':
				b.WriteByte('\r')
			case '"', '/', '\\':
				b.WriteByte(e)
			case 'x', 'u', 'U':
				size := 2
				switch e {
				case 'u':
					size = 4
				case 'U':
					size = 8
				}
				if i+size > len(s) {
					return "", 0, &offErr{i - 2, "short escape sequence"}
				}
				v, err := strconv.ParseUint(s[i:i+size], 16, 32)
				if err != nil || !utf8.ValidRune(rune(v)) {
					return "", 0, &offErr{i - 2, "invalid escape sequence"}
				}
				b.WriteRune(rune(v))
				i += size
			default:
				return "", 0, &offErr{i - 2, fmt.Sprintf("unknown escape sequence \\%c", e)}
			}
		default:
			b.WriteByte(c)
			i++
		}
	}
	return "", 0, &offErr{start, "unterminated double-quoted scalar (multi-line scalars are not supported)"}
}

// parseSingle decodes the single-quoted scalar that starts at s[i].
func parseSingle(s string, i int) (string, int, *offErr) {
	start := i
	i++
	var b strings.Builder
	for i < len(s) {
		if s[i] == '\'' {
			if i+1 < len(s) && s[i+1] == '\'' {
				b.WriteByte('\'')
				i += 2
				continue
			}
			return b.String(), i + 1, nil
		}
		b.WriteByte(s[i])
		i++
	}
	return "", 0, &offErr{start, "unterminated single-quoted scalar (multi-line scalars are not supported)"}
}
