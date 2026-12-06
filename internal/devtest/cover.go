package devtest

import (
	"bufio"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Block is a block of statements of a coverage profile.
type Block struct {
	StartLine, StartCol, EndLine, EndCol int
	Stmts, Count                         int
}

// Profile is a coverage profile, as go test -coverprofile writes it.
type Profile struct {
	Mode string // set, count or atomic
	// Files maps the import path of each file, such as
	// example.com/m/a/a.go, to its blocks.
	Files map[string][]Block
}

// ParseProfile reads a coverage profile. Its errors name the line.
func ParseProfile(r io.Reader) (*Profile, error) {
	p := &Profile{Files: map[string][]Block{}}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	n := 0
	for sc.Scan() {
		n++
		line := strings.TrimSpace(sc.Text())
		if n == 1 {
			mode, ok := strings.CutPrefix(line, "mode: ")
			if !ok {
				return nil, fmt.Errorf("coverage profile: line 1: want \"mode: ...\", got %q", line)
			}
			p.Mode = mode
			continue
		}
		if line == "" {
			continue
		}
		file, b, err := parseBlock(line)
		if err != nil {
			return nil, fmt.Errorf("coverage profile: line %d: %v", n, err)
		}
		p.Files[file] = append(p.Files[file], b)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("coverage profile: line %d: %w", n+1, err)
	}
	if n == 0 {
		return nil, fmt.Errorf("coverage profile: line 1: empty")
	}
	return p, nil
}

// parseBlock reads "file:l.c,l.c stmts count".
func parseBlock(line string) (string, Block, error) {
	var b Block
	colon := strings.LastIndexByte(line, ':')
	if colon <= 0 {
		return "", b, fmt.Errorf("no file name in %q", line)
	}
	fields := strings.Fields(line[colon+1:])
	if len(fields) != 3 {
		return "", b, fmt.Errorf("want l.c,l.c stmts count in %q", line)
	}
	start, end, ok := strings.Cut(fields[0], ",")
	if !ok {
		return "", b, fmt.Errorf("want l.c,l.c in %q", fields[0])
	}
	var err error
	if b.StartLine, b.StartCol, err = lineCol(start); err != nil {
		return "", b, err
	}
	if b.EndLine, b.EndCol, err = lineCol(end); err != nil {
		return "", b, err
	}
	if b.Stmts, err = nonNegative(fields[1]); err != nil {
		return "", b, err
	}
	if b.Count, err = nonNegative(fields[2]); err != nil {
		return "", b, err
	}
	return line[:colon], b, nil
}

func lineCol(s string) (int, int, error) {
	l, c, ok := strings.Cut(s, ".")
	if !ok {
		return 0, 0, fmt.Errorf("want line.column, got %q", s)
	}
	line, err := nonNegative(l)
	if err != nil {
		return 0, 0, err
	}
	col, err := nonNegative(c)
	return line, col, err
}

func nonNegative(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("want a number, got %q", s)
	}
	return n, nil
}

// Coverage keeps the last coverage of each package across runs, so that a
// run of some packages keeps the others. It is safe for concurrent use.
type Coverage struct {
	mu   sync.Mutex
	pkgs map[string]map[string][]Block // package → file → blocks
}

// FileCover is the coverage of one file, in statements.
type FileCover struct {
	Name           string // import path of the file
	Covered, Total int
}

// Merge records the profile of a run: the packages of pkgs that ran
// replace their last coverage; a package that failed to build keeps it.
// With nil pkgs, every package of p is taken.
func (c *Coverage) Merge(pkgs []Package, p *Profile) {
	if p == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pkgs == nil {
		c.pkgs = map[string]map[string][]Block{}
	}
	ran := map[string]bool{}
	for _, pk := range pkgs {
		if pk.Status != BuildError {
			ran[pk.Path] = true
			delete(c.pkgs, pk.Path)
		}
	}
	for file, blocks := range p.Files {
		pkg := path.Dir(file)
		if pkgs != nil && !ran[pkg] {
			continue
		}
		if c.pkgs[pkg] == nil {
			c.pkgs[pkg] = map[string][]Block{}
		}
		c.pkgs[pkg][file] = dedupe(append(c.pkgs[pkg][file], blocks...))
	}
}

// dedupe keeps one block per position, with the highest count: profiles
// of several test binaries can name the same block.
func dedupe(bs []Block) []Block {
	slices.SortFunc(bs, func(a, b Block) int {
		if a.StartLine != b.StartLine {
			return a.StartLine - b.StartLine
		}
		if a.StartCol != b.StartCol {
			return a.StartCol - b.StartCol
		}
		return b.Count - a.Count
	})
	return slices.CompactFunc(bs, func(a, b Block) bool {
		return a.StartLine == b.StartLine && a.StartCol == b.StartCol && a.EndLine == b.EndLine && a.EndCol == b.EndCol
	})
}

func count(bs []Block) (covered, total int) {
	for _, b := range bs {
		total += b.Stmts
		if b.Count > 0 {
			covered += b.Stmts
		}
	}
	return covered, total
}

// Total is the coverage of every package, in statements.
func (c *Coverage) Total() (covered, total int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, files := range c.pkgs {
		for _, bs := range files {
			cv, t := count(bs)
			covered, total = covered+cv, total+t
		}
	}
	return covered, total
}

// Package is the coverage of one package, in statements, and whether it
// is known.
func (c *Coverage) Package(pkg string) (covered, total int, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	files, ok := c.pkgs[pkg]
	for _, bs := range files {
		cv, t := count(bs)
		covered, total = covered+cv, total+t
	}
	return covered, total, ok
}

// Files is the coverage of each file of pkg, sorted by name.
func (c *Coverage) Files(pkg string) []FileCover {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []FileCover
	for name, bs := range c.pkgs[pkg] {
		cv, t := count(bs)
		out = append(out, FileCover{Name: name, Covered: cv, Total: t})
	}
	slices.SortFunc(out, func(a, b FileCover) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Blocks returns the blocks of a file, by its import path.
func (c *Coverage) Blocks(file string) []Block {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.pkgs[path.Dir(file)][file])
}
