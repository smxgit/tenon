package ci

import (
	"bufio"
	"encoding/json/v2"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
)

// event is a line of go test -json (test2json), or of go build -json
// for build failures.
type event struct {
	Action     string  `json:"Action"`
	Package    string  `json:"Package"`
	ImportPath string  `json:"ImportPath"`
	Test       string  `json:"Test"`
	Elapsed    float64 `json:"Elapsed"`
	Output     string  `json:"Output"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Text    string `xml:",chardata"`
}

type junitCase struct {
	Name      string        `xml:"name,attr"`
	Classname string        `xml:"classname,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
	Skipped   *struct{}     `xml:"skipped,omitempty"`
}

type junitSuite struct {
	Name     string      `xml:"name,attr"`
	Tests    int         `xml:"tests,attr"`
	Failures int         `xml:"failures,attr"`
	Skipped  int         `xml:"skipped,attr"`
	Time     string      `xml:"time,attr"`
	Cases    []junitCase `xml:"testcase"`
}

type junitSuites struct {
	XMLName  xml.Name     `xml:"testsuites"`
	Tests    int          `xml:"tests,attr"`
	Failures int          `xml:"failures,attr"`
	Skipped  int          `xml:"skipped,attr"`
	Suites   []junitSuite `xml:"testsuite"`
}

// pkgRun collects the events of a package.
type pkgRun struct {
	name     string
	tests    []string
	results  map[string]event
	output   map[string]*strings.Builder
	failed   bool
	elapsed  float64
	buildOut strings.Builder
}

// JUnit converts go test -json output into a JUnit XML report: a test
// suite per package, a test case per test and subtest, with the output
// of failed tests. A package that fails without a failing test (a build
// failure, a panic in TestMain) gets a case of its own. It returns the
// packages that failed. Lines that are not JSON are ignored.
func JUnit(events io.Reader, w io.Writer) ([]string, error) {
	var order []string
	pkgs := map[string]*pkgRun{}
	get := func(name string) *pkgRun {
		p, ok := pkgs[name]
		if !ok {
			p = &pkgRun{name: name, results: map[string]event{}, output: map[string]*strings.Builder{}}
			pkgs[name] = p
			order = append(order, name)
		}
		return p
	}
	sc := bufio.NewScanner(events)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e, json.RejectUnknownMembers(false)) != nil {
			continue
		}
		if e.Package == "" && e.ImportPath != "" {
			// go build -json: the import path may carry " [pkg.test]".
			name, _, _ := strings.Cut(e.ImportPath, " ")
			p := get(name)
			if e.Action == "build-output" {
				p.buildOut.WriteString(e.Output)
			}
			if e.Action == "build-fail" {
				p.failed = true
			}
			continue
		}
		if e.Package == "" {
			continue
		}
		p := get(e.Package)
		key := e.Test
		switch e.Action {
		case "run":
			if key != "" && !slices.Contains(p.tests, key) {
				p.tests = append(p.tests, key)
			}
		case "output":
			b := p.output[key]
			if b == nil {
				b = &strings.Builder{}
				p.output[key] = b
			}
			b.WriteString(e.Output)
		case "pass", "fail", "skip":
			if key == "" {
				p.failed = p.failed || e.Action == "fail"
				p.elapsed = e.Elapsed
				continue
			}
			if !slices.Contains(p.tests, key) {
				p.tests = append(p.tests, key)
			}
			p.results[key] = e
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	var out junitSuites
	var failed []string
	for _, name := range order {
		p := pkgs[name]
		s := junitSuite{Name: name, Time: seconds(p.elapsed)}
		failing := false
		for _, t := range p.tests {
			r := p.results[t]
			c := junitCase{Name: t, Classname: name, Time: seconds(r.Elapsed)}
			switch r.Action {
			case "fail", "":
				// No result: the package stopped during the test.
				c.Failure = &junitFailure{Message: "Failed", Text: text(p.output[t])}
				s.Failures++
				failing = true
			case "skip":
				c.Skipped = &struct{}{}
				s.Skipped++
			}
			s.Cases = append(s.Cases, c)
		}
		if p.failed && !failing {
			c := junitCase{Name: "(package)", Classname: name, Time: seconds(p.elapsed)}
			c.Failure = &junitFailure{Message: "Failed", Text: p.buildOut.String() + text(p.output[""])}
			s.Cases = append(s.Cases, c)
			s.Failures++
		}
		if p.failed || failing {
			failed = append(failed, name)
		}
		s.Tests = len(s.Cases)
		out.Tests += s.Tests
		out.Failures += s.Failures
		out.Skipped += s.Skipped
		out.Suites = append(out.Suites, s)
	}
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return nil, err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(out); err != nil {
		return nil, err
	}
	_, err := io.WriteString(w, "\n")
	return failed, err
}

func text(b *strings.Builder) string {
	if b == nil {
		return ""
	}
	return b.String()
}

func seconds(s float64) string { return strconv.FormatFloat(s, 'f', 3, 64) }

// Cobertura converts a cover profile into a Cobertura XML report, the
// coverage format CI servers read. module is the module path, dir its
// directory: file names are relative to it.
func Cobertura(profile io.Reader, module, dir string, w io.Writer) error {
	files := map[string]map[int]int{} // file → line → hits
	sc := bufio.NewScanner(profile)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if first {
			first = false
			if !strings.HasPrefix(line, "mode: ") {
				return errors.New("cover profile: no mode line")
			}
			continue
		}
		if line == "" {
			continue
		}
		file, start, end, hits, err := profileLine(line)
		if err != nil {
			return fmt.Errorf("cover profile: %q: %w", line, err)
		}
		lines := files[file]
		if lines == nil {
			lines = map[int]int{}
			files[file] = lines
		}
		for l := start; l <= end; l++ {
			lines[l] = max(lines[l], hits)
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	type xline struct {
		Number int `xml:"number,attr"`
		Hits   int `xml:"hits,attr"`
	}
	type xclass struct {
		Name       string   `xml:"name,attr"`
		Filename   string   `xml:"filename,attr"`
		LineRate   string   `xml:"line-rate,attr"`
		BranchRate string   `xml:"branch-rate,attr"`
		Complexity string   `xml:"complexity,attr"`
		Methods    struct{} `xml:"methods"`
		Lines      []xline  `xml:"lines>line"`
	}
	type xpackage struct {
		Name       string   `xml:"name,attr"`
		LineRate   string   `xml:"line-rate,attr"`
		BranchRate string   `xml:"branch-rate,attr"`
		Complexity string   `xml:"complexity,attr"`
		Classes    []xclass `xml:"classes>class"`
	}
	type xcoverage struct {
		XMLName         xml.Name   `xml:"coverage"`
		LineRate        string     `xml:"line-rate,attr"`
		BranchRate      string     `xml:"branch-rate,attr"`
		LinesCovered    int        `xml:"lines-covered,attr"`
		LinesValid      int        `xml:"lines-valid,attr"`
		BranchesCovered int        `xml:"branches-covered,attr"`
		BranchesValid   int        `xml:"branches-valid,attr"`
		Complexity      string     `xml:"complexity,attr"`
		Version         string     `xml:"version,attr"`
		Timestamp       string     `xml:"timestamp,attr"`
		Sources         []string   `xml:"sources>source"`
		Packages        []xpackage `xml:"packages>package"`
	}
	rate := func(covered, valid int) string {
		if valid == 0 {
			return "1"
		}
		return strconv.FormatFloat(float64(covered)/float64(valid), 'f', -1, 64)
	}
	byPkg := map[string][]string{}
	for f := range files {
		byPkg[path.Dir(f)] = append(byPkg[path.Dir(f)], f)
	}
	cov := xcoverage{BranchRate: "0", Complexity: "0", Version: "tenon", Timestamp: "0", Sources: []string{dir}}
	for _, pkg := range slices.Sorted(maps.Keys(byPkg)) {
		xp := xpackage{Name: pkg, BranchRate: "0", Complexity: "0"}
		pc, pv := 0, 0
		for _, f := range slices.Sorted(slices.Values(byPkg[pkg])) {
			rel := strings.TrimPrefix(strings.TrimPrefix(f, module), "/")
			xc := xclass{Name: strings.TrimSuffix(path.Base(f), ".go"), Filename: rel, BranchRate: "0", Complexity: "0"}
			c := 0
			for _, n := range slices.Sorted(maps.Keys(files[f])) {
				h := files[f][n]
				xc.Lines = append(xc.Lines, xline{n, h})
				if h > 0 {
					c++
				}
			}
			xc.LineRate = rate(c, len(xc.Lines))
			pc, pv = pc+c, pv+len(xc.Lines)
			xp.Classes = append(xp.Classes, xc)
		}
		xp.LineRate = rate(pc, pv)
		cov.LinesCovered, cov.LinesValid = cov.LinesCovered+pc, cov.LinesValid+pv
		cov.Packages = append(cov.Packages, xp)
	}
	cov.LineRate = rate(cov.LinesCovered, cov.LinesValid)
	if _, err := io.WriteString(w, xml.Header); err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(cov); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

// profileLine reads "file:l1.c1,l2.c2 statements count".
func profileLine(s string) (file string, start, end, hits int, err error) {
	i := strings.LastIndexByte(s, ':')
	if i <= 0 {
		return "", 0, 0, 0, errors.New("no file")
	}
	file = s[:i]
	f := strings.Fields(s[i+1:])
	if len(f) != 3 {
		return "", 0, 0, 0, errors.New("want a block, statements and a count")
	}
	a, b, ok := strings.Cut(f[0], ",")
	if !ok {
		return "", 0, 0, 0, errors.New("bad block")
	}
	pos := func(p string) (int, error) {
		l, _, ok := strings.Cut(p, ".")
		if !ok {
			return 0, errors.New("bad position")
		}
		return strconv.Atoi(l)
	}
	if start, err = pos(a); err != nil {
		return "", 0, 0, 0, err
	}
	if end, err = pos(b); err != nil {
		return "", 0, 0, 0, err
	}
	if start < 1 || end < start || end-start > 100000 {
		return "", 0, 0, 0, errors.New("bad line range")
	}
	if _, err = strconv.Atoi(f[1]); err != nil {
		return "", 0, 0, 0, err
	}
	if hits, err = strconv.Atoi(f[2]); err != nil || hits < 0 {
		return "", 0, 0, 0, errors.New("bad count")
	}
	return file, start, end, hits, nil
}
