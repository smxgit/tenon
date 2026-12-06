package devui

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/devtest"
)

// TestState is the state of continuous tests.
type TestState struct {
	// Running is set while a run is in progress.
	Running bool
	// Last is the last finished run; nil before the first.
	Last *devtest.Result
	// Full marks a run of every package: it replaces all earlier results.
	// Other runs replace the results of their packages only.
	Full bool
	// At is when Last finished.
	At time.Time
	// Off is set when continuous tests are off (tenon dev --no-tests).
	Off bool
	// Coverage is the coverage kept across runs; nil when unknown.
	Coverage *devtest.Coverage
}

// defaultEditor opens files in VS Code.
const defaultEditor = "vscode://file{file}:{line}"

// editorSchemes are the schemes an editor link may use.
var editorSchemes = []string{"vscode", "vscode-insiders", "idea", "subl", "txmt", "file", "http", "https"}

// SetTests records the state of continuous tests and tells open pages.
func (u *UI) SetTests(s TestState) {
	u.mu.Lock()
	if s.Last != nil && !s.Last.Canceled && s.Last != u.lastRun {
		if s.Full || u.known == nil {
			u.known = map[string]devtest.Package{}
		}
		for _, p := range s.Last.Packages {
			u.known[p.Path] = p
		}
		u.lastRun = s.Last
	}
	u.tests = s
	u.mu.Unlock()
	u.notify()
}

// merged is the latest result of every package that ran.
func (u *UI) merged() (devtest.Result, TestState) {
	u.mu.Lock()
	defer u.mu.Unlock()
	var r devtest.Result
	for _, p := range u.known {
		r.Packages = append(r.Packages, p)
		r.Passed += p.Passed
		switch p.Status {
		case devtest.Fail:
			r.Failed += max(len(slices.DeleteFunc(slices.Clone(p.Failures), func(f devtest.Failure) bool { return f.Test == "" })), 1)
		case devtest.BuildError:
			r.BuildErrors++
		}
	}
	slices.SortFunc(r.Packages, func(a, b devtest.Package) int { return strings.Compare(a.Path, b.Path) })
	return r, u.tests
}

// testBadge is the tests badge of the top bar, "" for none.
func (u *UI) testBadge() (text, class string) {
	r, s := u.merged()
	switch {
	case s.Off:
		return "", ""
	case s.Running:
		return "Tests running…", "wait"
	case len(r.Packages) == 0:
		return "", ""
	case r.BuildErrors > 0:
		return "Tests: build error", "fail"
	case r.Failed > 0:
		return fmt.Sprintf("Tests: %d failed", r.Failed), "fail"
	default:
		return fmt.Sprintf("Tests: %d passed", r.Passed), "ok"
	}
}

type failRow struct {
	devtest.Failure
	Link  template.URL // "" when no safe link
	Where string       // file:line, "" when unknown
}

type pkgRow struct {
	devtest.Package
	Cov      string // "50.0%" or ""
	Failures []failRow
}

type testsData struct {
	Off, Running, CanRun bool
	Summary              string
	At                   string
	Took                 string
	Total                string // total coverage
	Packages             []pkgRow
}

func (u *UI) testsPage(w http.ResponseWriter, r *http.Request) {
	v := u.view("tests", "Tests")
	res, s := u.merged()
	d := testsData{Off: s.Off, Running: s.Running, CanRun: u.o.RunAll != nil}
	if len(res.Packages) > 0 {
		d.Summary = res.Summary()
	}
	if !s.At.IsZero() && s.Last != nil {
		d.At, d.Took = s.At.Format(time.TimeOnly), fmt.Sprintf("%.1f s", s.Last.Took.Seconds())
	}
	if s.Coverage != nil {
		if cov, tot := s.Coverage.Total(); tot > 0 {
			d.Total = fmt.Sprintf("%s (%d of %d statements)", percent(cov, tot), cov, tot)
		}
	}
	for _, p := range res.Packages {
		row := pkgRow{Package: p}
		if s.Coverage != nil {
			if cov, tot, ok := s.Coverage.Package(p.Path); ok && tot > 0 {
				row.Cov = percent(cov, tot)
			}
		}
		if row.Cov == "" && p.Coverage >= 0 && p.Status != devtest.NoTests {
			row.Cov = fmt.Sprintf("%.1f%%", p.Coverage)
		}
		for _, f := range p.Failures {
			fr := failRow{Failure: f}
			if f.File != "" {
				fr.Where = fmt.Sprintf("%s:%d", f.File, f.Line)
				fr.Link = u.editorLink(u.absFile(p, f), f.Line)
			}
			row.Failures = append(row.Failures, fr)
		}
		d.Packages = append(d.Packages, row)
	}
	v.Data = d
	u.render(w, "tests", v)
}

func percent(cov, tot int) string {
	return fmt.Sprintf("%.1f%%", 100*float64(cov)/float64(tot))
}

// absFile is the absolute path of a failure's file: test output names
// files relative to the package, build errors relative to the module.
func (u *UI) absFile(p devtest.Package, f devtest.Failure) string {
	if filepath.IsAbs(f.File) {
		return f.File
	}
	base := p.Dir
	if p.Status == devtest.BuildError {
		base = u.o.Dir
	}
	if base == "" {
		return ""
	}
	abs, err := filepath.Abs(filepath.Join(base, filepath.FromSlash(f.File)))
	if err != nil {
		return ""
	}
	return abs
}

// editorLink fills the editor URL template, or returns "" when the result
// is not a link to an editor.
func (u *UI) editorLink(file string, line int) template.URL {
	if file == "" {
		return ""
	}
	segs := strings.Split(filepath.ToSlash(file), "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	p := strings.Join(segs, "/")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x on Windows
	}
	tmpl := u.o.Editor
	if tmpl == "" {
		tmpl = defaultEditor
	}
	s := strings.NewReplacer("{file}", p, "{line}", fmt.Sprint(line)).Replace(tmpl)
	parsed, err := url.Parse(s)
	if err != nil || !slices.Contains(editorSchemes, strings.ToLower(parsed.Scheme)) {
		return ""
	}
	//tenon:allow raw-html the scheme is checked against editorSchemes above, and the path is escaped
	return template.URL(s)
}

// runAll starts a run of every package.
func (u *UI) runAll(w http.ResponseWriter, r *http.Request) {
	if u.o.RunAll == nil {
		http.NotFound(w, r)
		return
	}
	u.o.RunAll()
	http.Redirect(w, r, "/_tenon/tests", http.StatusSeeOther)
}

type fileRow struct {
	devtest.FileCover
	Rel string
	Pct string
}

type sourceLine struct {
	N     int
	Text  string
	Class string // hit, miss or ""
}

type coverData struct {
	Pkg   string
	Files []fileRow
	File  string
	Pct   string
	Lines []sourceLine
}

// coverPage shows the files of a package (?pkg=) or the source of a file
// with its covered and uncovered lines (?file=).
func (u *UI) coverPage(w http.ResponseWriter, r *http.Request) {
	_, s := u.merged()
	if s.Coverage == nil || u.o.Module == "" {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	prefix := u.o.Module + "/"
	if pkg := q.Get("pkg"); pkg != "" {
		v := u.view("tests", "Coverage of "+pkg)
		d := coverData{Pkg: pkg}
		for _, f := range s.Coverage.Files(pkg) {
			fr := fileRow{FileCover: f, Rel: strings.TrimPrefix(f.Name, prefix)}
			if f.Total > 0 {
				fr.Pct = percent(f.Covered, f.Total)
			}
			d.Files = append(d.Files, fr)
		}
		v.Data = d
		u.render(w, "cover", v)
		return
	}
	file := q.Get("file")
	rel, ok := strings.CutPrefix(file, prefix)
	// Only Go files the profile names: an application page, same origin
	// as the Dev UI, must not read .env or other project files with it.
	blocks := s.Coverage.Blocks(file)
	if !ok || u.o.Dir == "" || !strings.HasSuffix(file, ".go") || len(blocks) == 0 {
		http.NotFound(w, r)
		return
	}
	root, err := os.OpenRoot(u.o.Dir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	src, err := root.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	hit, miss := map[int]bool{}, map[int]bool{}
	for _, b := range blocks {
		for l := b.StartLine; l <= b.EndLine && l-b.StartLine < 100000; l++ {
			if b.Count == 0 {
				miss[l] = true
			} else {
				hit[l] = true
			}
		}
	}
	v := u.view("tests", rel)
	d := coverData{File: rel}
	for i, text := range strings.Split(strings.TrimSuffix(string(src), "\n"), "\n") {
		n := i + 1
		l := sourceLine{N: n, Text: text}
		switch {
		case miss[n]:
			l.Class = "miss"
		case hit[n]:
			l.Class = "hit"
		}
		d.Lines = append(d.Lines, l)
	}
	cov, tot := 0, 0
	for _, b := range blocks {
		tot += b.Stmts
		if b.Count > 0 {
			cov += b.Stmts
		}
	}
	if tot > 0 {
		d.Pct = percent(cov, tot)
	}
	v.Data = d
	u.render(w, "cover", v)
}
