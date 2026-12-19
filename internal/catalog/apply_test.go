package catalog

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/scaffold"
)

// render writes a scaffolded app and reads it back as a Project.
func render(t *testing.T, db string) Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "shop")
	if _, err := scaffold.Write(scaffold.Options{Dir: dir, Module: "example.com/shop", TenonVersion: "v0.8.0", DB: db}); err != nil {
		t.Fatal(err)
	}
	p := Project{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		p[filepath.ToSlash(rel)] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// applied returns p with the changes of r.
func applied(p Project, r Result) Project {
	out := Project{}
	for k, v := range p {
		out[k] = v
	}
	for _, c := range r.Changes {
		out[c.Path] = c.New
	}
	return out
}

func change(t *testing.T, r Result, path string) Change {
	t.Helper()
	for _, c := range r.Changes {
		if c.Path == path {
			return c
		}
	}
	t.Fatalf("no change to %s in %v", path, paths(r))
	return Change{}
}

func paths(r Result) []string {
	var out []string
	for _, c := range r.Changes {
		out = append(out, c.Path)
	}
	return out
}

// fromImports drops the package doc, which tenon new writes per database.
func fromImports(b []byte) string {
	s := string(b)
	return s[strings.Index(s, "import ("):]
}

func mustLookup(t *testing.T, name string) Entry {
	t.Helper()
	e, ok := Lookup(name)
	if !ok {
		t.Fatalf("no entry %s", name)
	}
	return e
}

var readme = []byte("# Migrations\n")

// dbFiles are the files a database entry creates.
var dbFiles = map[string][]byte{"migrations/README.md": readme}

var fake = Entry{
	Name: "fake", Category: "test", Summary: "A fake module.",
	Wiring: Wiring{Kind: Install, Code: "fake.Module(fakeFiles)", Imports: []string{"example.com/fake"},
		Embed: "fake", Var: "fakeFiles", Detect: "fake.Module"},
	Keys: []Key{{Path: "fake.level", Type: "int", Default: "3"}},
}

func TestApplyDatabaseLikeTenonNew(t *testing.T) {
	nodb, want := render(t, ""), render(t, "sqlite")
	r, err := Apply(nodb, ".", mustLookup(t, "sqlite"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if got := fromImports(change(t, r, "main.go").New); got != fromImports(want["main.go"]) {
		t.Errorf("main.go =\n%s\nwant\n%s", got, fromImports(want["main.go"]))
	}
	if c := change(t, r, "migrations/README.md"); c.Old != nil || string(c.New) != string(readme) {
		t.Errorf("README change = %+v", c)
	}
	y := change(t, r, "config/application.yaml")
	if !strings.HasPrefix(string(y.New), string(y.Old)) || !strings.Contains(string(y.New), "## sqlite: ") {
		t.Errorf("application.yaml =\n%s", y.New)
	}
	if r.Installed || r.Snippet != "" {
		t.Errorf("result = %+v", r)
	}
}

func TestApplySecondDatabase(t *testing.T) {
	r, err := Apply(render(t, "sqlite"), ".", mustLookup(t, "pg"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	m := string(change(t, r, "main.go").New)
	if !strings.Contains(m, "a.Database(sqlite.Driver(), pg.Driver())") || !strings.Contains(m, `"github.com/smxgit/tenon/starters/pg"`) {
		t.Errorf("main.go =\n%s", m)
	}
	if strings.Count(m, "go:embed migrations") != 1 || slices.Contains(paths(r), "migrations/README.md") {
		t.Errorf("migrations added twice: %v\n%s", paths(r), m)
	}
}

func TestApplyInstall(t *testing.T) {
	r, err := Apply(render(t, ""), ".", fake, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	m := string(change(t, r, "main.go").New)
	for _, want := range []string{
		"\ta.Layout(layout)\n\ta.Install(fake.Module(fakeFiles))\n",
		"//go:embed config static\nvar assets embed.FS\n\n// fakeFiles are the files of fake.\n//\n//go:embed fake\nvar fakeFiles embed.FS\n",
		"\t\"example.com/fake\"\n",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("main.go lacks %q:\n%s", want, m)
		}
	}
	again, err := Apply(applied(render(t, ""), r), ".", fake, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Installed || len(again.Changes) != 0 {
		t.Errorf("second Apply = %+v", again)
	}
}

const closure = `package main

import (
	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(func(app *tenon.App) error {
		app.Access(web.Public())
		return nil
	})
}
`

func TestApplyClosure(t *testing.T) {
	e := fake
	e.Wiring.Embed, e.Wiring.Var, e.Wiring.Code = "", "", "fake.Module()"
	r, err := Apply(Project{"main.go": []byte(closure)}, ".", e, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if m := string(change(t, r, "main.go").New); !strings.Contains(m, "\t\tapp.Access(web.Public())\n\t\tapp.Install(fake.Module())\n") {
		t.Errorf("main.go =\n%s", m)
	}
}

const alias = `package main

import (
	"context"

	t "github.com/smxgit/tenon"
)

func main() {
	_ = t.RunContext(context.Background(), wire)
}

func wire(app *t.App) error {
	return nil
}
`

func TestApplyAlias(t *testing.T) {
	e := fake
	e.Wiring.Embed, e.Wiring.Var, e.Wiring.Code = "", "", "fake.Module()"
	r, err := Apply(Project{"main.go": []byte(alias)}, ".", e, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if m := string(change(t, r, "main.go").New); !strings.Contains(m, "func wire(app *t.App) error {\n\tapp.Install(fake.Module())\n\treturn nil") {
		t.Errorf("main.go =\n%s", m)
	}
}

func TestApplyWiringNotFound(t *testing.T) {
	p := Project{"main.go": []byte("package main\n\nfunc main() {}\n")}
	r, err := Apply(p, ".", fake, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if r.Snippet != "a.Install(fake.Module(fakeFiles))" || r.Note == "" || slices.Contains(paths(r), "main.go") {
		t.Errorf("result = %+v", r)
	}
}

func TestApplyYAML(t *testing.T) {
	e := fake
	e.Wiring = Wiring{Kind: ConfigOnly}
	main := []byte(closure)
	r, err := Apply(Project{"main.go": main}, ".", e, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if c := change(t, r, "config/application.yaml"); c.Old != nil || string(c.New) != e.YAML() {
		t.Errorf("created = %q", c.New)
	}
	r, err = Apply(Project{"main.go": main, "config/application.yaml": []byte("log:\n  level: info")}, ".", e, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if c := change(t, r, "config/application.yaml"); string(c.New) != "log:\n  level: info\n\n"+e.YAML() {
		t.Errorf("appended = %q", c.New)
	}
	again, err := Apply(applied(Project{"main.go": main, "config/application.yaml": []byte("x: 1\n")}, r), ".", e, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Changes) != 0 || !again.Installed {
		t.Errorf("second Apply = %+v", again)
	}
}

func TestApplySnippet(t *testing.T) {
	p := render(t, "sqlite")
	r, err := Apply(p, ".", mustLookup(t, "sql-sessions"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Changes) != 0 || r.Snippet != "a.SessionStore(security.NewSQLStore(db))" {
		t.Errorf("result = %+v", r)
	}
}

func TestInstalledLists(t *testing.T) {
	got, err := Installed(render(t, "sqlite"), ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sqlite", "log", "server", "security"} {
		if !slices.Contains(got, want) {
			t.Errorf("Installed = %v, lacks %s", got, want)
		}
	}
	if slices.Contains(got, "pg") || slices.Contains(got, "acme") {
		t.Errorf("Installed = %v", got)
	}
}

// wireOnly is a main package whose wiring function has no database.
func wireOnly(body string) string {
	return `package main

import (
	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() { tenon.Run(wire) }

func wire(a *tenon.App) error {
	a.Access(web.Public())
` + body + `	return nil
}
`
}

func TestApplyEmbedVarInAnotherFile(t *testing.T) {
	p := Project{
		"main.go":  []byte(wireOnly("")),
		"embed.go": []byte("package main\n\nimport \"embed\"\n\n//go:embed migrations\nvar migrations embed.FS\n"),
	}
	r, err := Apply(p, ".", mustLookup(t, "sqlite"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if m := string(change(t, r, "main.go").New); strings.Contains(m, "var migrations") {
		t.Errorf("migrations declared twice:\n%s", m)
	}
}

func TestApplyNameCollisionPrintsSnippet(t *testing.T) {
	for _, body := range []string{
		"\terr := a.Config().Err()\n\t_ = err\n",
		"\tdb, err := open()\n\t_, _ = db, err\n",
		"\tvar sub string\n\t_ = sub\n",
	} {
		r, err := Apply(Project{"main.go": []byte(wireOnly(body))}, ".", mustLookup(t, "sqlite"), dbFiles)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(paths(r), "main.go") || r.Snippet == "" || !strings.Contains(r.Note, "declares") {
			t.Errorf("body %q: result %+v", body, r)
		}
	}
	// A new variable next to err is fine.
	r, err := Apply(Project{"main.go": []byte(wireOnly("\tx, err := open()\n\t_, _ = x, err\n"))}, ".", mustLookup(t, "sqlite"), dbFiles)
	if err != nil || !slices.Contains(paths(r), "main.go") {
		t.Errorf("x, err: %v %+v", err, r)
	}
}

func TestApplyBuildConstraints(t *testing.T) {
	dev := "//go:build tenonnever\n\n" + strings.Replace(wireOnly(""), "wire", "wireDev", -1)
	p := Project{"a_dev.go": []byte(dev), "main.go": []byte(wireOnly(""))}
	r, err := Apply(p, ".", mustLookup(t, "sqlite"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(paths(r), "a_dev.go") || !slices.Contains(paths(r), "main.go") {
		t.Errorf("changed %v", paths(r))
	}
}

func TestApplySeveralRunCallsPrintsSnippet(t *testing.T) {
	other := strings.Replace(strings.Replace(wireOnly(""), "func main() { tenon.Run(wire) }", "func other() { tenon.Run(wire2) }", 1), "func wire(", "func wire2(", 1)
	p := Project{"main.go": []byte(wireOnly("")), "other.go": []byte(other)}
	r, err := Apply(p, ".", mustLookup(t, "sqlite"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(paths(r), "main.go") || slices.Contains(paths(r), "other.go") || r.Snippet == "" {
		t.Errorf("result %+v", r)
	}
}

func TestApplyLocalVariableNotTopLevelFunc(t *testing.T) {
	src := `package main

import "github.com/smxgit/tenon"

func main() {
	wire := func(a *tenon.App) error { return nil }
	tenon.Run(wire)
}

func wire(a *tenon.App) error {
	return nil
}
`
	r, err := Apply(Project{"main.go": []byte(src)}, ".", mustLookup(t, "sqlite"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(paths(r), "main.go") || r.Snippet == "" {
		t.Errorf("result %+v", r)
	}
}

func TestApplyMultiLineDatabaseCall(t *testing.T) {
	body := "\tdb := a.Database(\n\t\tsqlite.Driver(),\n\t)\n\t_ = db\n"
	src := strings.Replace(wireOnly(body), "\"github.com/smxgit/tenon/web\"", "\"github.com/smxgit/tenon/web\"\n\t\"github.com/smxgit/tenon/starters/sqlite\"", 1)
	r, err := Apply(Project{"main.go": []byte(src)}, ".", mustLookup(t, "pg"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if m := string(change(t, r, "main.go").New); !strings.Contains(m, "sqlite.Driver(), pg.Driver(),\n") && !strings.Contains(m, "sqlite.Driver(),\n\t\tpg.Driver(),\n") {
		t.Errorf("main.go =\n%s", m)
	}
}

func TestApplyBlankEmbedImport(t *testing.T) {
	src := strings.Replace(wireOnly(""), "import (\n", "import (\n\t_ \"embed\"\n\n", 1)
	r, err := Apply(Project{"main.go": []byte(src)}, ".", mustLookup(t, "sqlite"), dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	if m := string(change(t, r, "main.go").New); !strings.Contains(m, "\t\"embed\"\n") {
		t.Errorf("embed not imported by name:\n%s", m)
	}
}

func TestAuthEntry(t *testing.T) {
	e := mustLookup(t, "auth")
	if e.Wiring.Kind != Snippet || !strings.Contains(e.Wiring.Code, "security.NewAuth") || e.Example == "" {
		t.Errorf("auth = %+v", e)
	}
}

func TestApplyCreatesFiles(t *testing.T) {
	files := map[string][]byte{"fake/hello.html": []byte("hello"), "fake/hello.sample.json": []byte("{}")}
	r, err := Apply(render(t, ""), ".", fake, files)
	if err != nil {
		t.Fatal(err)
	}
	if c := change(t, r, "fake/hello.html"); c.Old != nil || string(c.New) != "hello" {
		t.Errorf("created %+v", c)
	}
	change(t, r, "fake/hello.sample.json")
}

func TestApplyKeepsExistingFiles(t *testing.T) {
	p := render(t, "")
	p["fake/hello.html"] = []byte("mine")
	r, err := Apply(p, ".", fake, map[string][]byte{"fake/hello.html": []byte("hello"), "fake/new.html": []byte("new")})
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(paths(r), "fake/hello.html") || !slices.Contains(paths(r), "fake/new.html") {
		t.Errorf("changes %v", paths(r))
	}
}

func TestApplyAfterDatabase(t *testing.T) {
	r, err := Apply(render(t, "sqlite"), ".", mustLookup(t, "jobs"), nil)
	if err != nil {
		t.Fatal(err)
	}
	m := string(change(t, r, "main.go").New)
	if !strings.Contains(m, "db := a.Database(sqlite.Driver())\n\ta.Install(jobs.Module(db))\n") || !strings.Contains(m, `"github.com/smxgit/tenon/jobs"`) {
		t.Errorf("main.go =\n%s", m)
	}
}

func TestApplyNeedsDatabase(t *testing.T) {
	_, err := Apply(render(t, ""), ".", mustLookup(t, "jobs"), nil)
	if err == nil || !strings.Contains(err.Error(), "add a database first: tenon add sqlite") {
		t.Errorf("err = %v", err)
	}
}

func TestApplyIgnore(t *testing.T) {
	e := fake
	e.Ignore = "/data/"
	p := render(t, "")
	r, err := Apply(p, ".", e, dbFiles)
	if err != nil {
		t.Fatal(err)
	}
	g := change(t, r, ".gitignore")
	if string(g.New) != string(p[".gitignore"])+"/data/\n" {
		t.Errorf(".gitignore = %q", g.New)
	}
	p[".gitignore"] = []byte("/shop\n/data/\n")
	r, _ = Apply(p, ".", e, dbFiles)
	if slices.Contains(paths(r), ".gitignore") {
		t.Errorf("/data/ added twice: %v", paths(r))
	}
	p[".gitignore"] = []byte("/shop")
	r, _ = Apply(p, ".", e, dbFiles)
	if g := change(t, r, ".gitignore"); string(g.New) != "/shop\n/data/\n" {
		t.Errorf("no final newline: %q", g.New)
	}
	delete(p, ".gitignore")
	r, _ = Apply(p, ".", e, dbFiles)
	if g := change(t, r, ".gitignore"); string(g.New) != "/data/\n" {
		t.Errorf("no .gitignore: %q", g.New)
	}
}

// TestApplyPackageNameTaken checks that an entry whose package name the
// main package already declares is printed, not wired into a build error.
func TestApplyPackageNameTaken(t *testing.T) {
	e := mustLookup(t, "files")
	for _, decl := range []string{"var files embed.FS", "func files() {}", "type files int", "const files = 1"} {
		p := Project{
			"main.go":   []byte(wireOnly("")),
			"assets.go": []byte("package main\n\nimport \"embed\"\n\nvar _ embed.FS\n\n" + decl + "\n"),
		}
		r, err := Apply(p, ".", e, nil)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(paths(r), "main.go") || r.Snippet != "a.Install(files.Module())" || !strings.Contains(r.Note, "declares files") {
			t.Errorf("%s: result %+v", decl, r)
		}
	}
}

const errorViewMain = `package main

import (
	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/starters/sqlite"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

func wire(a *tenon.App) error {
	a.Access(web.Public())
	a.Layout(layout)
	db := a.Database(sqlite.Driver())
	a.Router().ErrorView(errorPage)
	a.Page("/", home())
	_ = db
	return nil
}
`

// A module may declare routes, and ErrorView must come before any route:
// tenon add puts its line after an ErrorView call, wherever that is.
func TestApplyAfterErrorView(t *testing.T) {
	e := fake
	e.Wiring.Embed, e.Wiring.Var, e.Wiring.Code = "", "", "fake.Module()"
	for _, entry := range []Entry{e, mustLookup(t, "jobs")} {
		r, err := Apply(Project{"main.go": []byte(errorViewMain)}, ".", entry, nil)
		if err != nil {
			t.Fatal(err)
		}
		m := string(change(t, r, "main.go").New)
		want := "\ta.Router().ErrorView(errorPage)\n\ta.Install(" + entry.Wiring.Code + ")\n\ta.Page(\"/\", home())\n"
		if !strings.Contains(m, want) {
			t.Errorf("%s: main.go =\n%s", entry.Name, m)
		}
	}
}

// Every router default must come before the first route, whatever its
// form: a.Layout or a.Access after a.Database, or a router held in a
// variable.
func TestApplyAfterRouterDefaults(t *testing.T) {
	for name, body := range map[string]string{
		"layout after database": "\tdb := a.Database(sqlite.Driver())\n\ta.Layout(layout)\n\ta.Access(web.Public())\n",
		"router variable":       "\tdb := a.Database(sqlite.Driver())\n\tr := a.Router()\n\tr.ErrorView(errorPage)\n\tr.SetLayout(layout)\n",
	} {
		src := strings.Replace(errorViewMain, "\ta.Access(web.Public())\n\ta.Layout(layout)\n\tdb := a.Database(sqlite.Driver())\n\ta.Router().ErrorView(errorPage)\n", body, 1)
		if src == errorViewMain {
			t.Fatal("replacement failed")
		}
		r, err := Apply(Project{"main.go": []byte(src)}, ".", mustLookup(t, "jobs"), nil)
		if err != nil {
			t.Fatal(err)
		}
		m := string(change(t, r, "main.go").New)
		if !strings.Contains(m, "\ta.Install(jobs.Module(db))\n\ta.Page(\"/\", home())\n") {
			t.Errorf("%s: main.go =\n%s", name, m)
		}
	}
}
