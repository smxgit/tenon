// Package devtest runs the tests of a module for tenon dev: it finds the
// packages a change can affect, runs go test -json on them and reads the
// result, with coverage.
package devtest

import (
	"bufio"
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Status is the outcome of a package.
type Status string

// Package outcomes.
const (
	Pass       Status = "pass"
	Fail       Status = "fail"
	BuildError Status = "build-error"
	NoTests    Status = "no-tests"
)

// maxOutput caps the output kept for one failure.
const maxOutput = 64 << 10

const truncated = "\n…(truncated)"

// Failure is a failing test, or a package that failed to build or failed
// outside its tests.
type Failure struct {
	Test   string // "" for a package-level failure
	Output string
	// File and Line are the first file:line of a .go file in Output, as
	// printed (relative to the package directory, or ./ for build errors).
	File string
	Line int
}

// Package is the result of one package.
type Package struct {
	Path     string
	Dir      string // the package directory, set by Run
	Status   Status
	Elapsed  time.Duration
	Passed   int     // tests and subtests that passed, leaves only
	Coverage float64 // percent of statements; -1 when unknown
	Failures []Failure
}

// Result is the result of a run.
type Result struct {
	Packages    []Package // sorted by Path
	Passed      int       // tests
	Failed      int       // tests
	BuildErrors int       // packages
	Took        time.Duration
	Canceled    bool
	// Profile is the coverage profile of the run, when it asked for one.
	Profile *Profile
}

// Summary is one line about the result: "41 passed, 1 failed (shop)",
// "1 build error (shop)" or "no tests".
func (r Result) Summary() string {
	var parts []string
	if r.Passed+r.Failed > 0 {
		s := fmt.Sprintf("%d passed", r.Passed)
		if r.Failed > 0 {
			s += fmt.Sprintf(", %d failed (%s)", r.Failed, r.paths(Fail))
		}
		parts = append(parts, s)
	}
	if r.BuildErrors > 0 {
		parts = append(parts, fmt.Sprintf("%d build error%s (%s)", r.BuildErrors, plural(r.BuildErrors), r.paths(BuildError)))
	}
	if len(parts) == 0 {
		return "no tests"
	}
	return strings.Join(parts, ", ")
}

func (r Result) paths(s Status) string {
	var ps []string
	for _, p := range r.Packages {
		if p.Status == s {
			ps = append(ps, p.Path)
		}
	}
	return strings.Join(ps, ", ")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// event is a line of go test -json.
type event struct {
	Action      string  `json:"Action"`
	Package     string  `json:"Package"`
	ImportPath  string  `json:"ImportPath"`
	Test        string  `json:"Test"`
	Elapsed     float64 `json:"Elapsed"`
	Output      string  `json:"Output"`
	FailedBuild string  `json:"FailedBuild"`
}

type testState struct {
	output capped
	action string // pass, fail or skip once finished
}

type pkgState struct {
	action      string
	failedBuild string
	elapsed     float64
	output      capped
	coverage    float64
	tests       map[string]*testState
	order       []string
}

// capped is output that stops growing at maxOutput.
type capped struct {
	b    strings.Builder
	full bool
}

func (c *capped) add(s string) {
	if c.full {
		return
	}
	if c.b.Len()+len(s) > maxOutput {
		c.b.WriteString(s[:maxOutput-c.b.Len()])
		c.b.WriteString(truncated)
		c.full = true
		return
	}
	c.b.WriteString(s)
}

var (
	coverageRE = regexp.MustCompile(`coverage: ([0-9.]+)% of statements`)
	fileLineRE = regexp.MustCompile(`(?m)^\s*([^\s:]+\.go):(\d+)(?::\d+)?:`)
)

// Parse reads a go test -json stream. Lines that are not JSON events,
// such as go command messages, are ignored.
func Parse(r io.Reader) (Result, error) {
	pkgs := map[string]*pkgState{}
	build := map[string]*capped{}
	get := func(path string) *pkgState {
		p, ok := pkgs[path]
		if !ok {
			p = &pkgState{coverage: -1, tests: map[string]*testState{}}
			pkgs[path] = p
		}
		return p
	}
	br := bufio.NewReader(r)
	for {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var ev event
			if json.Unmarshal(line, &ev) == nil {
				apply(ev, get, build)
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Result{}, err
		}
	}
	return collect(pkgs, build), nil
}

func apply(ev event, get func(string) *pkgState, build map[string]*capped) {
	switch ev.Action {
	case "build-output":
		c, ok := build[ev.ImportPath]
		if !ok {
			c = &capped{}
			build[ev.ImportPath] = c
		}
		c.add(ev.Output)
		return
	case "build-fail":
		return
	}
	if ev.Package == "" {
		return
	}
	p := get(ev.Package)
	if ev.Test == "" {
		switch ev.Action {
		case "output":
			p.output.add(ev.Output)
			if m := coverageRE.FindStringSubmatch(ev.Output); m != nil {
				p.coverage, _ = strconv.ParseFloat(m[1], 64)
			}
		case "pass", "fail", "skip":
			p.action, p.elapsed, p.failedBuild = ev.Action, ev.Elapsed, ev.FailedBuild
		}
		return
	}
	t, ok := p.tests[ev.Test]
	if !ok {
		t = &testState{}
		p.tests[ev.Test] = t
		p.order = append(p.order, ev.Test)
	}
	switch ev.Action {
	case "output":
		t.output.add(ev.Output)
	case "pass", "fail", "skip":
		t.action = ev.Action
	}
}

func collect(pkgs map[string]*pkgState, build map[string]*capped) Result {
	var r Result
	for path, ps := range pkgs {
		p := Package{Path: path, Coverage: ps.coverage, Elapsed: time.Duration(ps.elapsed * float64(time.Second))}
		parents, failedBelow := family(ps)
		for _, name := range ps.order {
			t := ps.tests[name]
			switch {
			case !parents[name] && t.action == "pass":
				p.Passed++
			// A parent counts only when it failed on its own: after
			// subtests that passed, in a cleanup, a leak check.
			case t.action == "fail" && !failedBelow[name]:
				p.Failures = append(p.Failures, failure(name, t.output.b.String()))
			}
		}
		switch {
		case ps.action == "fail" && ps.failedBuild != "":
			p.Status = BuildError
			out := ps.output.b.String()
			if c, ok := build[ps.failedBuild]; ok {
				out = c.b.String()
			}
			p.Failures = []Failure{failure("", out)}
		case ps.action == "fail":
			p.Status = Fail
			if len(p.Failures) == 0 {
				p.Failures = []Failure{failure("", ps.output.b.String())}
			}
		case (ps.action == "skip" || ps.action == "pass") && len(ps.order) == 0:
			p.Status = NoTests
		default:
			p.Status = Pass
		}
		switch p.Status {
		case BuildError:
			r.BuildErrors++
		case Fail:
			r.Failed += max(countTests(p.Failures), 1)
		}
		r.Passed += p.Passed
		r.Packages = append(r.Packages, p)
	}
	slices.SortFunc(r.Packages, func(a, b Package) int { return strings.Compare(a.Path, b.Path) })
	return r
}

// countTests counts the failures that are tests.
func countTests(fs []Failure) int {
	n := 0
	for _, f := range fs {
		if f.Test != "" {
			n++
		}
	}
	return n
}

// family returns the tests that have subtests, and those with a subtest
// that failed.
func family(ps *pkgState) (parents, failedBelow map[string]bool) {
	parents, failedBelow = map[string]bool{}, map[string]bool{}
	for _, name := range ps.order {
		failed := ps.tests[name].action == "fail"
		for i := strings.LastIndexByte(name, '/'); i > 0; i = strings.LastIndexByte(name[:i], '/') {
			parents[name[:i]] = true
			if failed {
				failedBelow[name[:i]] = true
			}
		}
	}
	return parents, failedBelow
}

func failure(test, output string) Failure {
	f := Failure{Test: test, Output: output}
	if m := fileLineRE.FindStringSubmatch(output); m != nil {
		f.File = m[1]
		f.Line, _ = strconv.Atoi(m[2])
	}
	return f
}
