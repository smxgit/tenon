package scaffold

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/smxgit/tenon/internal/gen"
)

// Resource describes a resource for tenon gen resource: a table, its
// repository, a JSON API, HTML pages and their tests.
type Resource struct {
	// Dir is the directory of the application's main package.
	Dir string
	// Name is the Go name of the entity, singular: Article.
	Name string
	// Fields are name:type pairs, such as title:string, or
	// name:type:null for a nullable column (due:time:null).
	Fields []string
	// Table is the table name; the snake_case plural of Name by default.
	Table string
}

// fieldKinds are the field types tenon gen resource knows.
var fieldKinds = []string{"string", "text", "int", "float", "bool", "time", "uuid"}

// rfield is a field as the templates use it.
type rfield struct {
	Name, Column, Kind, GoType, Label string
	Null                              bool
	// Validate is the validate tag of the JSON input, without the key.
	Validate string
	// SQL types per database, NOT NULL included.
	PG, MySQL, SQLite string
	// Samples for the tests: a JSON value, a form value, and the text the
	// list page shows for it.
	JSON, Form, Shown string
	// Required is set for non-null strings, which must not be empty.
	Required bool
	// Cell shows the field of an entity in the list, Input edits it in the
	// form (html/template, dot being the page data).
	Cell, Input string
}

type resourceData struct {
	Name, Var, Plural, PluralVar, Table, Path, Snake string
	// Human and HumanPlural name the resource in pages: blog post(s);
	// Title is the heading of its list: Blog posts.
	Human, HumanPlural, Title string
	Version, Migration        string
	Fields                    []rfield
	Pages, Tests              bool
	Time, UUIDField, Strconv  bool
	// Parse is set when a form value is parsed (numbers, times, UUIDs).
	Parse bool
	// Cols is the number of columns of the list.
	Cols int
	// Required is the first required field, for the validation tests.
	Required *rfield
}

var (
	goName      = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	fieldName   = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	migrationNo = regexp.MustCompile(`^(\d+)_`)
)

// initialisms are written in capitals in Go names.
var initialisms = map[string]string{"id": "ID", "url": "URL", "uri": "URI", "uuid": "UUID", "ip": "IP", "api": "API", "html": "HTML", "http": "HTTP", "json": "JSON", "sql": "SQL"}

func camel(snake string) string {
	var b strings.Builder
	for part := range strings.SplitSeq(snake, "_") {
		if part == "" {
			continue
		}
		if up, ok := initialisms[part]; ok {
			b.WriteString(up)
			continue
		}
		b.WriteString(strings.ToUpper(part[:1]) + part[1:])
	}
	return b.String()
}

// snakeOf turns a Go name into snake_case: BlogPost, blog_post.
func snakeOf(name string) string {
	var b strings.Builder
	rs := []rune(name)
	for i, r := range rs {
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(rs[i-1]) || (i+1 < len(rs) && unicode.IsLower(rs[i+1]) && unicode.IsUpper(rs[i-1]))) {
				b.WriteByte('_')
			}
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return b.String()
}

// plural is a simple English plural: post, posts; category, categories;
// box, boxes.
func plural(s string) string {
	switch {
	case strings.HasSuffix(s, "y") && len(s) > 1 && !strings.ContainsRune("aeiou", rune(s[len(s)-2])):
		return s[:len(s)-1] + "ies"
	case strings.HasSuffix(s, "s"), strings.HasSuffix(s, "x"), strings.HasSuffix(s, "z"),
		strings.HasSuffix(s, "ch"), strings.HasSuffix(s, "sh"):
		return s + "es"
	}
	return s + "s"
}

func lowerFirst(s string) string {
	for k, v := range initialisms {
		if strings.HasPrefix(s, v) && (len(s) == len(v) || unicode.IsUpper(rune(s[len(v)]))) {
			return k + s[len(v):]
		}
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// parseField reads name:type[:null].
func parseField(spec string) (rfield, error) {
	name, kind, ok := strings.Cut(spec, ":")
	if !ok {
		return rfield{}, fmt.Errorf("%q: want name:type, such as title:string", spec)
	}
	if !fieldName.MatchString(name) {
		return rfield{}, fmt.Errorf("%q: a field name is lowercase letters, digits and _", name)
	}
	if slices.Contains([]string{"id", "created_at", "updated_at"}, name) {
		return rfield{}, fmt.Errorf("%q: the resource has it already", name)
	}
	f := rfield{Name: camel(name), Column: name, Label: strings.ReplaceAll(name, "_", " ")}
	f.Label = strings.ToUpper(f.Label[:1]) + f.Label[1:]
	kind, f.Null = strings.CutSuffix(kind, ":null")
	if !slices.Contains(fieldKinds, kind) {
		return rfield{}, fmt.Errorf("%q: unknown type %q (%s, then :null for a nullable column)", spec, kind, strings.Join(fieldKinds, ", "))
	}
	if kind == "bool" && f.Null {
		return rfield{}, fmt.Errorf("%q: a checkbox has two states: use bool", spec)
	}
	f.Kind = kind
	switch kind {
	case "string":
		f.GoType, f.PG, f.MySQL, f.SQLite = "string", "VARCHAR(255)", "VARCHAR(255)", "TEXT"
		f.JSON, f.Form, f.Shown = `"Sample `+f.Label+`"`, "Sample "+f.Label, "Sample "+f.Label
	case "text":
		f.GoType, f.PG, f.MySQL, f.SQLite = "string", "TEXT", "TEXT", "TEXT"
		f.JSON, f.Form, f.Shown = `"Some `+strings.ToLower(f.Label)+` text"`, "Some "+strings.ToLower(f.Label)+" text", "Some "+strings.ToLower(f.Label)+" text"
	case "int":
		f.GoType, f.PG, f.MySQL, f.SQLite = "int64", "BIGINT", "BIGINT", "INTEGER"
		f.JSON, f.Form, f.Shown = "42", "42", "42"
	case "float":
		f.GoType, f.PG, f.MySQL, f.SQLite = "float64", "DOUBLE PRECISION", "DOUBLE", "REAL"
		f.JSON, f.Form, f.Shown = "2.5", "2.5", "2.5"
	case "bool":
		f.GoType, f.PG, f.MySQL, f.SQLite = "bool", "BOOLEAN", "BOOLEAN", "BOOLEAN"
		f.JSON, f.Form, f.Shown = "true", "on", "yes"
	case "time":
		f.GoType, f.PG, f.MySQL, f.SQLite = "time.Time", "TIMESTAMPTZ", "DATETIME(6)", "DATETIME"
		f.JSON, f.Form, f.Shown = `"2026-03-01T09:30:00Z"`, "2026-03-01T09:30", "2026-03-01 09:30"
	case "uuid":
		f.GoType, f.PG, f.MySQL, f.SQLite = "uuid.UUID", "UUID", "VARCHAR(36)", "VARCHAR(36)"
		f.JSON, f.Form, f.Shown = `"0192f0e0-1a2b-7c3d-8e4f-000000000001"`, "0192f0e0-1a2b-7c3d-8e4f-000000000001", "0192f0e0-1a2b-7c3d-8e4f-000000000001"
	}
	val := "{{.Form." + f.Name + "}}"
	switch kind {
	case "text":
		req := ""
		if !f.Null {
			req = " required"
		}
		f.Input = `<textarea name="` + name + `" rows="4"` + req + `>` + val + `</textarea>`
	case "int":
		f.Input = `<input type="number" step="1" name="` + name + `" value="` + val + `">`
	case "float":
		f.Input = `<input type="number" step="any" name="` + name + `" value="` + val + `">`
	case "bool":
		f.Input = `<input type="checkbox" name="` + name + `"{{if .Form.` + f.Name + `}} checked{{end}}>`
	case "time":
		f.Input = `<input type="datetime-local" name="` + name + `" value="` + val + `">`
	default:
		f.Input = `<input name="` + name + `" value="` + val + `"`
		if kind == "string" {
			f.Input += ` maxlength="255"`
		}
		if kind == "string" && !f.Null {
			f.Input += ` required`
		}
		f.Input += `>`
	}
	// show writes the value of expr, an entity field or dot.
	show := func(expr string) string {
		switch kind {
		case "bool":
			return "{{if " + expr + "}}yes{{else}}no{{end}}"
		case "time":
			if expr == "." {
				return `{{.UTC.Format "2006-01-02 15:04"}}`
			}
			return "{{" + expr + `.UTC.Format "2006-01-02 15:04"}}`
		}
		return "{{" + expr + "}}"
	}
	if f.Null {
		f.Cell = "{{with ." + f.Name + "}}" + show(".") + "{{end}}"
	} else {
		f.Cell = show("." + f.Name)
	}
	if f.Null {
		f.GoType = "*" + f.GoType
	} else {
		f.PG, f.MySQL, f.SQLite = f.PG+" NOT NULL", f.MySQL+" NOT NULL", f.SQLite+" NOT NULL"
		switch kind {
		case "string":
			f.Required, f.Validate = true, "required,max=255"
		case "text":
			f.Required, f.Validate = true, "required,max=10000"
		}
	}
	return f, nil
}

// WriteResource writes the files of a resource into the application in
// r.Dir, runs tenon generate there, and returns the files written,
// relative to r.Dir.
func WriteResource(r Resource) ([]string, error) {
	if !goName.MatchString(r.Name) {
		return nil, fmt.Errorf("gen resource: %q: the name is a Go type name, singular, such as Article", r.Name)
	}
	if len(r.Fields) == 0 {
		return nil, errors.New("gen resource: give the fields, such as title:string body:text")
	}
	snake := snakeOf(r.Name)
	d := resourceData{Name: r.Name, Snake: snake, Var: lowerFirst(r.Name), Table: r.Table}
	d.Plural = plural(r.Name)
	d.PluralVar = lowerFirst(d.Plural)
	d.Human = strings.ReplaceAll(snake, "_", " ")
	d.HumanPlural = plural(d.Human)
	d.Title = strings.ToUpper(d.HumanPlural[:1]) + d.HumanPlural[1:]
	if d.Table == "" {
		d.Table = plural(snake)
	}
	if !fieldName.MatchString(d.Table) {
		return nil, fmt.Errorf("gen resource: table %q: lowercase letters, digits and _", d.Table)
	}
	d.Path = "/" + strings.ReplaceAll(d.Table, "_", "-")
	seen := map[string]bool{}
	for _, spec := range r.Fields {
		f, err := parseField(spec)
		if err != nil {
			return nil, fmt.Errorf("gen resource: %w", err)
		}
		if seen[f.Column] {
			return nil, fmt.Errorf("gen resource: field %q twice", f.Column)
		}
		seen[f.Column] = true
		switch f.Kind {
		case "time":
			d.Time = true
		case "uuid":
			d.UUIDField = true
		case "int", "float":
			d.Strconv = true
		}
		d.Fields = append(d.Fields, f)
	}
	d.Parse = d.Time || d.UUIDField || d.Strconv || slices.ContainsFunc(d.Fields, func(f rfield) bool { return f.Kind == "string" })
	d.Cols = len(d.Fields) + 1
	for i := range d.Fields {
		if d.Fields[i].Required {
			d.Required = &d.Fields[i]
			break
		}
	}

	// The application: a migrations directory, html/template pages, the
	// start helper of tenon new's tests.
	migDir := filepath.Join(r.Dir, "migrations")
	entries, err := os.ReadDir(migDir)
	if err != nil {
		return nil, fmt.Errorf("gen resource: %s: no migrations directory; create the application with tenon new app --db sqlite (or pg, mysql), or wire a.Database and a.Migrations and create it", r.Dir)
	}
	d.Version = nextVersion(entries)
	d.Migration = d.Version + "_create_" + d.Table
	pages, _ := os.ReadFile(filepath.Join(r.Dir, "pages.go"))
	_, err = os.Stat(filepath.Join(r.Dir, "templates"))
	d.Pages = err == nil && strings.Contains(string(pages), "var templates =")
	tests, _ := os.ReadFile(filepath.Join(r.Dir, "main_test.go"))
	d.Tests = strings.Contains(string(tests), "func start(t *testing.T) string")

	out := map[string]string{
		"migrations/" + d.Migration + ".pg.up.sql":     "files/resource/up.sql.tmpl#pg",
		"migrations/" + d.Migration + ".mysql.up.sql":  "files/resource/up.sql.tmpl#mysql",
		"migrations/" + d.Migration + ".sqlite.up.sql": "files/resource/up.sql.tmpl#sqlite",
		"migrations/" + d.Migration + ".down.sql":      "files/resource/down.sql.tmpl",
		snake + ".go": "files/resource/resource.go.tmpl",
	}
	if d.Pages {
		out[snake+"_pages.go"] = "files/resource/pages.go.tmpl"
		out["templates/"+d.Table+".html"] = "files/resource/page.html.tmpl"
	}
	if d.Tests {
		out[snake+"_test.go"] = "files/resource/test.go.tmpl"
	}
	names := make([]string, 0, len(out))
	for name := range out {
		if _, err := os.Stat(filepath.Join(r.Dir, filepath.FromSlash(name))); err == nil {
			return nil, fmt.Errorf("gen resource: %s exists already", name)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	rendered := map[string][]byte{}
	for _, name := range names {
		tmpl, dialect, _ := strings.Cut(out[name], "#")
		content, err := renderResource(tmpl, struct {
			resourceData
			Dialect string
		}{d, dialect})
		if err != nil {
			return nil, err
		}
		rendered[name] = content
	}
	for _, name := range names {
		dst := filepath.Join(r.Dir, filepath.FromSlash(name))
		if err := os.WriteFile(dst, rendered[name], 0o644); err != nil {
			return nil, err
		}
	}
	if _, err := gen.Dir(r.Dir); err != nil {
		return names, fmt.Errorf("gen resource: tenon generate: %w", err)
	}
	return names, nil
}

// MountLine is the line to add to wire for a resource.
func MountLine(name string) string { return "mount" + plural(name) + "(a, db)" }

func renderResource(name string, d any) ([]byte, error) { return render(name, d) }

// nextVersion returns the number after the highest migration of entries,
// on four digits.
func nextVersion(entries []os.DirEntry) string {
	last := 0
	for _, e := range entries {
		if m := migrationNo.FindStringSubmatch(e.Name()); m != nil {
			n, _ := strconv.Atoi(m[1])
			last = max(last, n)
		}
	}
	return fmt.Sprintf("%04d", last+1)
}

// NextMigration returns the version of the next migration of dir, the
// migrations directory: 0001 when it is empty or absent.
func NextMigration(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return nextVersion(entries), nil
}
