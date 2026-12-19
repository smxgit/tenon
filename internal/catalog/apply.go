package catalog

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/format"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const tenonPath = "github.com/smxgit/tenon"

// ConfigFile is where Apply appends an entry's keys, in the main
// package's directory (the configuration is embedded from there).
const ConfigFile = "config/application.yaml"

// Project is the files Apply reads, by slash path from the module root.
type Project map[string][]byte

// Change is a file Apply changes; Old is nil for a file it creates.
type Change struct {
	Path     string
	Old, New []byte
}

// Result is what Apply would change.
type Result struct {
	Changes []Change
	// Installed reports an entry already there: Changes is empty.
	Installed bool
	// Snippet is code to paste by hand: for a Snippet entry, or when the
	// wiring function cannot be found.
	Snippet string
	// Note says why the snippet is printed, "" otherwise.
	Note string
}

// pkgFile is a parsed Go file of the main package.
type pkgFile struct {
	path string
	src  []byte
	file *ast.File
}

// wiring is the wiring function found in the main package.
type wiring struct {
	f     *pkgFile
	body  *ast.BlockStmt
	app   string // name of its *tenon.App parameter
	tenon string // local name of the tenon import in its file
}

type parsed struct {
	dir   string // the main package directory
	fset  *token.FileSet
	files []*pkgFile
}

func parsePkg(p Project, mainPkg string) (*parsed, error) {
	dir := path.Clean(mainPkg)
	ps := &parsed{dir: dir, fset: token.NewFileSet()}
	var names []string
	for name := range p {
		if path.Dir(name) == dir && strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	ctxt := build.Default
	ctxt.JoinPath = path.Join
	ctxt.OpenFile = func(name string) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(p[name])), nil
	}
	for _, name := range names {
		if ok, err := ctxt.MatchFile(dir, path.Base(name)); err != nil || !ok {
			continue // not in the default build: tenon add leaves it alone
		}
		f, err := parser.ParseFile(ps.fset, name, p[name], parser.ParseComments)
		if err != nil {
			return nil, err
		}
		ps.files = append(ps.files, &pkgFile{path: name, src: p[name], file: f})
	}
	return ps, nil
}

// localName returns the name file uses for the import path, "" if it does
// not import it.
func localName(f *ast.File, importPath string) string {
	for _, imp := range f.Imports {
		if p, _ := strconv.Unquote(imp.Path.Value); p == importPath {
			if imp.Name != nil {
				if imp.Name.Name == "_" || imp.Name.Name == "." {
					continue // not usable as a name
				}
				return imp.Name.Name
			}
			return path.Base(p)
		}
	}
	return ""
}

// findWiring finds the function passed to tenon.Run or tenon.RunContext.
// It returns why not, when there is no such call, several, or the argument
// is not a function literal or a top-level function.
func (ps *parsed) findWiring() (*wiring, string) {
	type found struct {
		pf  *pkgFile
		tn  string
		arg ast.Expr
	}
	var calls []found
	for _, pf := range ps.files {
		tn := localName(pf.file, tenonPath)
		if tn == "" {
			continue
		}
		ast.Inspect(pf.file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == tn {
				switch {
				case sel.Sel.Name == "Run" && len(call.Args) >= 1:
					calls = append(calls, found{pf, tn, call.Args[0]})
				case sel.Sel.Name == "RunContext" && len(call.Args) >= 2:
					calls = append(calls, found{pf, tn, call.Args[1]})
				}
			}
			return true
		})
	}
	switch len(calls) {
	case 0:
		return nil, "no call to tenon.Run or tenon.RunContext was found in package " + ps.dir
	case 1:
	default:
		return nil, "package " + ps.dir + " calls tenon.Run or tenon.RunContext several times"
	}
	c := calls[0]
	switch a := c.arg.(type) {
	case *ast.FuncLit:
		if w := newWiring(c.pf, a.Type, a.Body, c.tn); w != nil {
			return w, ""
		}
	case *ast.Ident:
		// A local variable is not the top-level function of that name.
		if a.Obj == nil || a.Obj.Kind == ast.Fun {
			for _, other := range ps.files {
				for _, d := range other.file.Decls {
					if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == a.Name && fd.Body != nil {
						if w := newWiring(other, fd.Type, fd.Body, localName(other.file, tenonPath)); w != nil {
							return w, ""
						}
					}
				}
			}
		}
	}
	return nil, "the wiring function given to tenon.Run in package " + ps.dir + " is not a function literal or a top-level function"
}

func newWiring(pf *pkgFile, ft *ast.FuncType, body *ast.BlockStmt, tn string) *wiring {
	if tn == "" || ft.Params == nil || len(ft.Params.List) != 1 || len(ft.Params.List[0].Names) != 1 {
		return nil
	}
	return &wiring{f: pf, body: body, app: ft.Params.List[0].Names[0].Name, tenon: tn}
}

// detected reports a call of the entry's Detect selector in the package.
func (ps *parsed) detected(w Wiring) bool {
	_, fn, ok := strings.Cut(w.Detect, ".")
	if !ok {
		return false
	}
	for _, pf := range ps.files {
		locals := map[string]bool{}
		for _, imp := range w.Imports {
			if n := localName(pf.file, imp); n != "" {
				locals[n] = true
			}
		}
		found := false
		ast.Inspect(pf.file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == fn {
				if x, ok := sel.X.(*ast.Ident); ok && locals[x.Name] {
					found = true
				}
			}
			return !found
		})
		if found {
			return true
		}
	}
	return false
}

// isInstalled reports whether e is already in the project.
func isInstalled(p Project, ps *parsed, e Entry) bool {
	switch e.Wiring.Kind {
	case Core:
		return true
	case ConfigOnly:
		return bytes.Contains(p[path.Join(ps.dir, ConfigFile)], []byte("## "+e.Name+": "))
	}
	return ps.detected(e.Wiring)
}

// Installed returns the names of the catalog entries the project has.
func Installed(p Project, mainPkg string) ([]string, error) {
	ps, err := parsePkg(p, mainPkg)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range All() {
		if isInstalled(p, ps, e) {
			out = append(out, e.Name)
		}
	}
	return out, nil
}

// Apply returns the changes that add e to the project: the wiring line,
// its imports and embedded files, and its keys, commented, in
// config/application.yaml. mainPkg is the main package directory; files
// are created relative to it when they are absent: the README of a new
// migrations directory, the example templates of a module.
func Apply(p Project, mainPkg string, e Entry, files map[string][]byte) (Result, error) {
	ps, err := parsePkg(p, mainPkg)
	if err != nil {
		return Result{}, err
	}
	if isInstalled(p, ps, e) {
		return Result{Installed: true}, nil
	}
	if e.Wiring.After == "Database" {
		if w, _ := ps.findWiring(); w != nil && ps.databaseCall(w) == nil {
			return Result{}, fmt.Errorf("%s needs a database: add a database first: tenon add sqlite (or pg, mysql)", e.Name)
		}
	}
	var r Result
	if e.Wiring.Kind == Snippet {
		r.Snippet = e.Wiring.Code
	} else if e.Wiring.Kind == Install || e.Wiring.Kind == Database {
		w, why := ps.findWiring()
		if w == nil {
			r.Snippet = snippet(e, "a")
			r.Note = why + ": add this line to the wiring function yourself"
		} else if why := ps.conflict(w, e); why != "" {
			r.Snippet = snippet(e, w.app)
			r.Note = why + ": add this line to the wiring function yourself"
		} else {
			changes, err := ps.wire(p, w, e, files)
			if err != nil {
				return Result{}, err
			}
			r.Changes = append(r.Changes, changes...)
		}
	}
	if c, ok := yamlChange(p, path.Join(ps.dir, ConfigFile), e); ok {
		r.Changes = append(r.Changes, c)
	}
	if c, ok := ignoreChange(p, e); ok {
		r.Changes = append(r.Changes, c)
	}
	return r, nil
}

// ignoreChange appends e.Ignore to the .gitignore at the module root, or
// creates it, unless the line is there.
func ignoreChange(p Project, e Entry) (Change, bool) {
	if e.Ignore == "" {
		return Change{}, false
	}
	old := p[GitIgnore]
	for line := range strings.Lines(string(old)) {
		if strings.TrimSpace(line) == e.Ignore {
			return Change{}, false
		}
	}
	b := slices.Clone(old)
	if len(b) > 0 && b[len(b)-1] != '\n' {
		b = append(b, '\n')
	}
	return Change{Path: GitIgnore, Old: old, New: append(b, e.Ignore+"\n"...)}, true
}

func snippet(e Entry, app string) string {
	if e.Wiring.Kind == Database {
		return "db := " + app + ".Database(" + e.Wiring.Code + ")"
	}
	return app + ".Install(" + e.Wiring.Code + ")"
}

func yamlChange(p Project, file string, e Entry) (Change, bool) {
	block := e.YAML()
	if block == "" {
		return Change{}, false
	}
	old, ok := p[file]
	if !ok {
		return Change{Path: file, New: []byte(block)}, true
	}
	if bytes.Contains(old, []byte("## "+e.Name+": ")) {
		return Change{}, false
	}
	n := slices.Clone(old)
	if len(n) > 0 && n[len(n)-1] != '\n' {
		n = append(n, '\n')
	}
	n = append(n, '\n')
	n = append(n, block...)
	return Change{Path: file, Old: old, New: n}, true
}

// edit is an insertion at a byte offset of a file.
type edit struct {
	at   int
	text string
}

func (ps *parsed) offset(pos token.Pos) int { return ps.fset.Position(pos).Offset }

// wire returns the changes of the Go files for an Install or Database entry.
func (ps *parsed) wire(p Project, w *wiring, e Entry, files map[string][]byte) ([]Change, error) {
	var edits []edit
	imports := slices.Clone(e.Wiring.Imports)
	var created []Change
	at := ps.insertionPoint(w)
	if e.Wiring.After == "Database" {
		at = ps.offset(ps.statementOf(w, ps.databaseCall(w)).End())
	}
	// A module may declare routes, and router defaults panic once a
	// route exists: the line goes after the last of them.
	if end := ps.routerDefaultsEnd(w); end > at {
		at = end
	}
	if e.Wiring.Kind == Install {
		edits = append(edits, edit{at, "\n\t" + w.app + ".Install(" + e.Wiring.Code + ")"})
		if e.Wiring.Embed != "" && !ps.declared(e.Wiring.Var) {
			edits = append(edits, ps.embedVar(w.f, e.Wiring.Var, e.Wiring.Embed,
				"// "+e.Wiring.Var+" are the files of "+e.Name+".\n//\n"))
			imports = append(imports, "embed")
		}
		created = ps.create(p, files)
	} else if call := ps.databaseCall(w); call != nil {
		at, text := ps.offset(call.Rparen), e.Wiring.Code
		if len(call.Args) > 0 {
			at, text = ps.offset(call.Args[len(call.Args)-1].End()), ", "+text
		}
		edits = append(edits, edit{at, text})
	} else {
		a := w.app
		edits = append(edits, edit{at, "\n\n\tdb := " + a + ".Database(" + e.Wiring.Code + ")\n" +
			"\tsub, err := fs.Sub(migrations, \"migrations\")\n\tif err != nil {\n\t\treturn err\n\t}\n" +
			"\t" + a + ".Migrations(sub)\n" +
			"\t_ = db // tenon gen resource prints the line that mounts a resource on db"})
		imports = append(imports, "io/fs")
		if !ps.declared("migrations") {
			edits = append(edits, ps.embedVar(w.f, "migrations", "migrations",
				"// migrations are the SQL migrations, applied in order: see their README.\n//\n"))
			imports = append(imports, "embed")
		}
		created = ps.create(p, files)
	}
	edits = append(edits, ps.importEdits(w.f, imports)...)
	src, err := apply(w.f.src, edits)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", w.f.path, err)
	}
	return append([]Change{{Path: w.f.path, Old: w.f.src, New: src}}, created...), nil
}

// create returns the files to create: those the project lacks, in path
// order.
func (ps *parsed) create(p Project, files map[string][]byte) []Change {
	var out []Change
	for _, name := range slices.Sorted(maps.Keys(files)) {
		full := path.Join(ps.dir, name)
		if _, ok := p[full]; !ok {
			out = append(out, Change{Path: full, New: files[name]})
		}
	}
	return out
}

// insertionPoint is the end of the last leading a.Install, a.Access or
// a.Layout call of the wiring function, or the start of its body.
func (ps *parsed) insertionPoint(w *wiring) int {
	at := ps.offset(w.body.Lbrace) + 1
	for _, st := range w.body.List {
		es, ok := st.(*ast.ExprStmt)
		if !ok {
			break
		}
		call, ok := es.X.(*ast.CallExpr)
		if !ok {
			break
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			break
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok || x.Name != w.app || !slices.Contains([]string{"Install", "Access", "Layout"}, sel.Sel.Name) {
			break
		}
		at = ps.offset(st.End())
	}
	return at
}

// routerDefaultsEnd is the end of the last statement of the wiring
// function's body that sets a router default (<app>.Access, <app>.Layout,
// or Access, ErrorView, SetLayout on <app>.Router() or on a variable
// holding it), or -1. Setting a default panics once a route exists.
func (ps *parsed) routerDefaultsEnd(w *wiring) int {
	routers := map[string]bool{}
	isRouter := func(x ast.Expr) bool {
		switch x := x.(type) {
		case *ast.Ident:
			return routers[x.Name]
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Router" {
				return false
			}
			id, ok := sel.X.(*ast.Ident)
			return ok && id.Name == w.app
		}
		return false
	}
	end := -1
	for _, st := range w.body.List {
		ast.Inspect(st, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, rhs := range n.Rhs {
					if id, ok := n.Lhs[min(i, len(n.Lhs)-1)].(*ast.Ident); ok && isRouter(rhs) {
						routers[id.Name] = true
					}
				}
			case *ast.CallExpr:
				fun := n.Fun
				if ix, ok := fun.(*ast.IndexExpr); ok { // a.Layout[T](...)
					fun = ix.X
				}
				sel, ok := fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == w.app && (sel.Sel.Name == "Access" || sel.Sel.Name == "Layout") {
					end = ps.offset(st.End())
				} else if isRouter(sel.X) && slices.Contains([]string{"Access", "ErrorView", "SetLayout"}, sel.Sel.Name) {
					end = ps.offset(st.End())
				}
			}
			return true
		})
	}
	return end
}

// statementOf returns the statement of the wiring function's body that
// holds n.
func (ps *parsed) statementOf(w *wiring, n ast.Node) ast.Stmt {
	for _, st := range w.body.List {
		if st.Pos() <= n.Pos() && n.End() <= st.End() {
			return st
		}
	}
	return nil
}

// databaseCall finds a.Database(...) in the wiring function.
func (ps *parsed) databaseCall(w *wiring) *ast.CallExpr {
	var found *ast.CallExpr
	ast.Inspect(w.body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && found == nil {
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Database" {
				if x, ok := sel.X.(*ast.Ident); ok && x.Name == w.app {
					found = call
				}
			}
		}
		return found == nil
	})
	return found
}

// declared reports a top-level variable called name in the package.
func (ps *parsed) declared(name string) bool {
	for _, pf := range ps.files {
		if declaredIn(pf.file, name) {
			return true
		}
	}
	return false
}

// declaredTop reports whether a file of the package declares name at the
// top level, as a variable, constant, type or function.
func (ps *parsed) declaredTop(name string) bool {
	for _, pf := range ps.files {
		for _, d := range pf.file.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == name {
					return true
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch sp := sp.(type) {
					case *ast.ValueSpec:
						for _, id := range sp.Names {
							if id.Name == name {
								return true
							}
						}
					case *ast.TypeSpec:
						if sp.Name.Name == name {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

func declaredIn(f *ast.File, name string) bool {
	for _, d := range f.Decls {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.VAR {
			for _, sp := range gd.Specs {
				for _, id := range sp.(*ast.ValueSpec).Names {
					if id.Name == name {
						return true
					}
				}
			}
		}
	}
	return false
}

// embedVar declares an embedded directory after the last embed variable,
// or after the imports.
func (ps *parsed) embedVar(pf *pkgFile, name, dir, comment string) edit {
	var after ast.Node
	for _, d := range pf.file.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		if gd.Tok == token.IMPORT {
			if after == nil {
				after = gd
			}
			continue
		}
		if gd.Tok == token.VAR && gd.Doc != nil && strings.Contains(gd.Doc.Text(), "go:embed") || gd.Tok == token.VAR && hasEmbed(gd) {
			after = gd
		}
	}
	at := 0
	if after != nil {
		at = ps.offset(after.End())
	} else {
		at = ps.offset(pf.file.Name.End())
	}
	return edit{at, "\n\n" + comment + "//go:embed " + dir + "\nvar " + name + " embed.FS"}
}

// hasEmbed reports a var declaration whose doc has a //go:embed
// directive (Doc.Text drops directives).
func hasEmbed(gd *ast.GenDecl) bool {
	if gd.Doc == nil {
		return false
	}
	for _, c := range gd.Doc.List {
		if strings.HasPrefix(c.Text, "//go:embed ") {
			return true
		}
	}
	return false
}

// importEdits adds the missing imports: the standard library in the first
// group, the others in the last.
func (ps *parsed) importEdits(pf *pkgFile, imports []string) []edit {
	var std, other []string
	for _, imp := range imports {
		if localName(pf.file, imp) != "" || slices.Contains(std, imp) || slices.Contains(other, imp) {
			continue
		}
		if first, _, _ := strings.Cut(imp, "/"); strings.Contains(first, ".") {
			other = append(other, imp)
		} else {
			std = append(std, imp)
		}
	}
	if len(std)+len(other) == 0 {
		return nil
	}
	lines := func(paths []string) string {
		var b strings.Builder
		for _, p := range paths {
			b.WriteString("\n\t" + strconv.Quote(p))
		}
		return b.String()
	}
	var decl *ast.GenDecl
	for _, d := range pf.file.Decls {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.IMPORT {
			decl = gd
			break
		}
	}
	if decl == nil {
		return []edit{{ps.offset(pf.file.Name.End()), "\n\nimport (" + lines(std) + lines(other) + "\n)"}}
	}
	if !decl.Lparen.IsValid() {
		// import "x": make it a block.
		return []edit{
			{ps.offset(decl.TokPos) + len("import"), " (" + lines(std) + "\n\t"},
			{ps.offset(decl.End()), lines(other) + "\n)"},
		}
	}
	return []edit{
		{ps.offset(decl.Lparen) + 1, lines(std)},
		{ps.offset(decl.Rparen), strings.TrimPrefix(lines(other)+"\n", "\n")},
	}
}

// apply inserts the edits and formats the result.
func apply(src []byte, edits []edit) ([]byte, error) {
	slices.SortStableFunc(edits, func(a, b edit) int { return b.at - a.at })
	out := slices.Clone(src)
	for _, e := range edits {
		if e.text == "" {
			continue
		}
		out = slices.Insert(out, e.at, []byte(e.text)...)
	}
	return format.Source(out)
}

// conflict says why the wiring cannot be inserted: a Database block would
// declare db, sub and err where the wiring function already declares them,
// or pass a driver to a call that spreads a slice.
func (ps *parsed) conflict(w *wiring, e Entry) string {
	for _, imp := range e.Wiring.Imports {
		if name := path.Base(imp); ps.declaredTop(name) {
			return "the main package declares " + name + ", which is the name of the package " + imp +
				" (rename it: tenon new calls its embed.FS assets)"
		}
	}
	if e.Wiring.Kind != Database {
		return ""
	}
	if call := ps.databaseCall(w); call != nil {
		if call.Ellipsis.IsValid() {
			return "the call to Database passes a slice with ..."
		}
		return ""
	}
	block := []string{"db", "sub", "err"}
	for _, st := range w.body.List {
		switch st := st.(type) {
		case *ast.AssignStmt:
			if st.Tok != token.DEFINE {
				continue
			}
			allOurs := true
			for _, lhs := range st.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || id.Name == "_" {
					continue
				}
				if id.Name == "db" || id.Name == "sub" {
					return "the wiring function already declares " + id.Name
				}
				if !slices.Contains(block, id.Name) {
					allOurs = false
				}
			}
			if allOurs {
				return "the wiring function declares err again after where db would go"
			}
		case *ast.DeclStmt:
			if gd, ok := st.Decl.(*ast.GenDecl); ok {
				for _, sp := range gd.Specs {
					if vs, ok := sp.(*ast.ValueSpec); ok {
						for _, id := range vs.Names {
							if slices.Contains(block, id.Name) {
								return "the wiring function already declares " + id.Name
							}
						}
					}
				}
			}
		}
	}
	return ""
}
