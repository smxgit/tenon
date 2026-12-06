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

var fake = Entry{
	Name: "fake", Category: "test", Summary: "A fake module.",
	Wiring: Wiring{Kind: Install, Code: "fake.Module(fakeFiles)", Imports: []string{"example.com/fake"},
		Embed: "fake", Var: "fakeFiles", Detect: "fake.Module"},
	Keys: []Key{{Path: "fake.level", Type: "int", Default: "3"}},
}

func TestApplyDatabaseLikeTenonNew(t *testing.T) {
	nodb, want := render(t, ""), render(t, "sqlite")
	r, err := Apply(nodb, ".", mustLookup(t, "sqlite"), readme)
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
	r, err := Apply(render(t, "sqlite"), ".", mustLookup(t, "pg"), readme)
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
	r, err := Apply(render(t, ""), ".", fake, readme)
	if err != nil {
		t.Fatal(err)
	}
	m := string(change(t, r, "main.go").New)
	for _, want := range []string{
		"\ta.Layout(layout)\n\ta.Install(fake.Module(fakeFiles))\n",
		"//go:embed config static\nvar files embed.FS\n\n// fakeFiles are the files of fake.\n//\n//go:embed fake\nvar fakeFiles embed.FS\n",
		"\t\"example.com/fake\"\n",
	} {
		if !strings.Contains(m, want) {
			t.Errorf("main.go lacks %q:\n%s", want, m)
		}
	}
	again, err := Apply(applied(render(t, ""), r), ".", fake, readme)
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
	r, err := Apply(Project{"main.go": []byte(closure)}, ".", e, readme)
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
	r, err := Apply(Project{"main.go": []byte(alias)}, ".", e, readme)
	if err != nil {
		t.Fatal(err)
	}
	if m := string(change(t, r, "main.go").New); !strings.Contains(m, "func wire(app *t.App) error {\n\tapp.Install(fake.Module())\n\treturn nil") {
		t.Errorf("main.go =\n%s", m)
	}
}

func TestApplyWiringNotFound(t *testing.T) {
	p := Project{"main.go": []byte("package main\n\nfunc main() {}\n")}
	r, err := Apply(p, ".", fake, readme)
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
	r, err := Apply(Project{"main.go": main}, ".", e, readme)
	if err != nil {
		t.Fatal(err)
	}
	if c := change(t, r, "config/application.yaml"); c.Old != nil || string(c.New) != e.YAML() {
		t.Errorf("created = %q", c.New)
	}
	r, err = Apply(Project{"main.go": main, "config/application.yaml": []byte("log:\n  level: info")}, ".", e, readme)
	if err != nil {
		t.Fatal(err)
	}
	if c := change(t, r, "config/application.yaml"); string(c.New) != "log:\n  level: info\n\n"+e.YAML() {
		t.Errorf("appended = %q", c.New)
	}
	again, err := Apply(applied(Project{"main.go": main, "config/application.yaml": []byte("x: 1\n")}, r), ".", e, readme)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Changes) != 0 || !again.Installed {
		t.Errorf("second Apply = %+v", again)
	}
}

func TestApplySnippet(t *testing.T) {
	p := render(t, "sqlite")
	r, err := Apply(p, ".", mustLookup(t, "sql-sessions"), readme)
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
