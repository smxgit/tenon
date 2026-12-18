// Package catalog lists every feature Tenon offers, for tenon add and the
// Dev UI: what it does, how it is wired, its configuration keys and an
// example. The keys, summaries and examples are generated from the Go
// sources by go run ./internal/catalog/gen; sources.go says what each
// entry is.
package catalog

import (
	"cmp"
	"slices"
	"strings"
)

// Kind says how an entry is switched on.
type Kind int

const (
	// Core is built in and always on: documented, never added.
	Core Kind = iota
	// Install is a module: a.Install(<Code>).
	Install
	// Database is a database driver: a.Database(<Code>) and migrations.
	Database
	// Snippet needs the application's own objects: its code is printed,
	// never edited in.
	Snippet
	// ConfigOnly is switched on by configuration keys.
	ConfigOnly
)

// Wiring is how an entry enters the wiring function.
type Wiring struct {
	Kind Kind
	// Code is the expression or statement: mail.Module(mailFiles) for
	// Install, sqlite.Driver() for Database, the code to print for Snippet.
	Code string
	// Imports are the import paths Code needs.
	Imports []string
	// Embed is the directory Code embeds, "" if none.
	Embed string
	// Var is the name of the embed variable.
	Var string
	// Detect is the selector whose call marks the entry installed, such
	// as sqlite.Driver; "" for Core.
	Detect string
	// After is "Database" when the line goes after the statement that
	// calls a.Database, which it uses; Apply refuses without one.
	After string
}

// Key is a configuration key of an entry.
type Key struct {
	Path     string // dotted path, such as datasource.url
	Type     string // string, int, bool, duration, list of string…
	Default  string // the default tag, "" if none
	Doc      string // the field's doc comment
	Required bool
	Secret   bool
}

// Entry is a feature of the catalog.
type Entry struct {
	Name, Category string
	// Summary is one sentence, Description the rest of the doc.
	Summary, Description string
	// Module is the Go module to add with go get (a starter), "" for the
	// root module.
	Module  string
	Wiring  Wiring
	Keys    []Key
	Example string // usage example, Go statements
	// Ignore is a line that tenon add appends to the project's .gitignore,
	// such as a directory the module writes to; "" for none.
	Ignore string
	// Note is printed once the entry is added, such as what a deployment
	// needs; "" for none.
	Note string
	// Requires are the entries tenon add adds first when they are not
	// installed.
	Requires []string
}

// All returns the entries sorted by category, then name.
func All() []Entry {
	out := slices.Clone(entries)
	slices.SortFunc(out, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(a.Category, b.Category), cmp.Compare(a.Name, b.Name))
	})
	return out
}

// Lookup returns the entry called name.
func Lookup(name string) (Entry, bool) {
	i := slices.IndexFunc(entries, func(e Entry) bool { return e.Name == name })
	if i < 0 {
		return Entry{}, false
	}
	return entries[i], true
}

// YAML returns the entry's keys as a commented YAML block, ready to
// uncomment, under a "## <name>: <summary>" line that stays a comment: nested by path segment, each key preceded by the first
// sentence of its doc and whether it is required or secret, with its
// default as value. It is "" for an entry without keys.
func (e Entry) YAML() string {
	if len(e.Keys) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## " + e.Name + ": " + e.Summary + "\n")
	var open []string // the segments of the maps written so far
	for _, k := range e.Keys {
		segs := strings.Split(k.Path, ".")
		parents := segs[:len(segs)-1]
		common := 0
		for common < len(open) && common < len(parents) && open[common] == parents[common] {
			common++
		}
		for i := common; i < len(parents); i++ {
			b.WriteString("# " + strings.Repeat("  ", i) + parents[i] + ":\n")
		}
		open = parents
		indent := "# " + strings.Repeat("  ", len(parents))
		var notes []string
		if k.Required {
			notes = append(notes, "required")
		}
		if k.Secret {
			notes = append(notes, "secret")
		}
		comment := firstSentence(k.Doc)
		if len(notes) > 0 {
			comment = strings.TrimSpace(comment + " (" + strings.Join(notes, ", ") + ")")
		}
		if comment != "" {
			b.WriteString(indent + "# " + comment + "\n")
		}
		line := indent + segs[len(segs)-1] + ":"
		if v := k.Default; v != "" {
			line += " " + yamlScalar(v)
		} else if v := zero(k.Type); v != "" {
			line += " " + v
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

// zero is the value a key without default has, written so that the
// uncommented line still binds; "" for a string, which stays empty.
func zero(typ string) string {
	switch {
	case typ == "bool":
		return "false"
	case typ == "int", typ == "float":
		return "0"
	case typ == "duration":
		return "0s"
	case strings.HasPrefix(typ, "list of "):
		return "[]"
	}
	return ""
}

// yamlScalar quotes a default that YAML would not read back as written.
func yamlScalar(s string) string {
	if strings.ContainsAny(s, ":#{}[],&*!|>'\"%@`") || strings.TrimSpace(s) != s {
		return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
	}
	return s
}

// firstSentence is the text up to the first period followed by a space
// or the end, on one line.
func firstSentence(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	for i := 0; i < len(s); i++ {
		if s[i] == '.' && (i+1 == len(s) || s[i+1] == ' ') {
			return s[:i+1]
		}
	}
	return s
}
