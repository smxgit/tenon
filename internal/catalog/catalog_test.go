package catalog

import (
	"bytes"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/yaml"
)

func TestCatalogUpToDate(t *testing.T) {
	want, err := Generate("../..")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("catalog_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("catalog_gen.go is stale: run: go run ./internal/catalog/gen")
	}
}

func key(t *testing.T, e Entry, path string) Key {
	t.Helper()
	for _, k := range e.Keys {
		if k.Path == path {
			return k
		}
	}
	t.Fatalf("%s has no key %s; keys: %v", e.Name, path, e.Keys)
	return Key{}
}

func TestKeysFromStructs(t *testing.T) {
	sqlite, ok := Lookup("sqlite")
	if !ok {
		t.Fatal("no sqlite entry")
	}
	url := key(t, sqlite, "datasource.url")
	if url.Type != "string" || !url.Required || !url.Secret || !strings.HasPrefix(url.Doc, "URL locates the database") {
		t.Errorf("datasource.url = %+v", url)
	}
	if k := key(t, sqlite, "datasource.max-open-conns"); k.Type != "int" || k.Default != "10" {
		t.Errorf("max-open-conns = %+v", k)
	}
	if k := key(t, sqlite, "datasource.conn-max-lifetime"); k.Type != "duration" || k.Default != "30m" {
		t.Errorf("conn-max-lifetime = %+v", k)
	}
	if k := key(t, sqlite, "data.migrate-on-start"); k.Type != "bool" {
		t.Errorf("migrate-on-start = %+v", k)
	}
	server, _ := Lookup("server")
	tls := false
	for _, k := range server.Keys {
		if strings.HasPrefix(k.Path, "server.tls.") {
			tls = true
		}
		if strings.HasPrefix(k.Type, "list of ") && k.Path == "server.trusted-proxies" {
			continue
		}
	}
	if !tls {
		t.Errorf("server has no server.tls.* key: %v", server.Keys)
	}
	if k := key(t, server, "server.trusted-proxies"); !strings.HasPrefix(k.Type, "list of ") {
		t.Errorf("trusted-proxies = %+v", k)
	}
}

func TestKebab(t *testing.T) {
	for in, want := range map[string]string{"MaxConns": "max-conns", "HTTPPort": "http-port", "URL": "url", "MigrateOnStart": "migrate-on-start"} {
		if got := kebab(in); got != want {
			t.Errorf("kebab(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestYAMLBlock(t *testing.T) {
	e, _ := Lookup("sqlite")
	y := e.YAML()
	head := "## sqlite: " + e.Summary + "\n" +
		"# datasource:\n" +
		"#   # URL locates the database: postgres://..., mysql://..., sqlite:path. (required, secret)\n" +
		"#   url:\n"
	if !strings.HasPrefix(y, head) {
		t.Fatalf("YAML() =\n%s\nwant prefix\n%s", y, head)
	}
	if !strings.Contains(y, "#   max-open-conns: 10\n") || !strings.Contains(y, "# data:\n") || !strings.Contains(y, "#   migrate-on-start: false\n") {
		t.Errorf("YAML() =\n%s", y)
	}
	for _, entry := range All() {
		var plain strings.Builder
		for line := range strings.SplitSeq(entry.YAML(), "\n") {
			plain.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "#"), " ") + "\n")
		}
		if _, err := yaml.Parse([]byte(plain.String())); err != nil {
			t.Errorf("%s: uncommented YAML does not parse: %v\n%s", entry.Name, err, plain.String())
		}
	}
}

func TestEveryEntryComplete(t *testing.T) {
	name := regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	seen := map[string]bool{}
	for _, e := range All() {
		if !name.MatchString(e.Name) || seen[e.Name] {
			t.Errorf("bad or duplicate name %q", e.Name)
		}
		seen[e.Name] = true
		if e.Category == "" || e.Summary == "" {
			t.Errorf("%s: category %q, summary %q", e.Name, e.Category, e.Summary)
		}
		if e.Wiring.Kind == Core || e.Wiring.Kind == ConfigOnly {
			continue
		}
		if e.Example == "" {
			t.Errorf("%s: no example", e.Name)
			continue
		}
		if _, err := parser.ParseFile(token.NewFileSet(), "x.go", "package x\nfunc f() {\n"+e.Example+"\n}\n", 0); err != nil {
			t.Errorf("%s: example does not parse: %v\n%s", e.Name, err, e.Example)
		}
	}
	if len(seen) < 14 {
		t.Errorf("%d entries", len(seen))
	}
}

func TestCatalogFiles(t *testing.T) {
	e, ok := Lookup("files")
	if !ok {
		t.Fatal("no files entry")
	}
	for path, def := range map[string]string{"files.dir": "data/files", "files.public-path": "/files", "files.public-url": ""} {
		if k := key(t, e, path); k.Default != def {
			t.Errorf("%s default = %q", path, k.Default)
		}
	}
	if e.Ignore != "/data/files/" || !strings.Contains(e.Note, "volume") || !strings.Contains(e.Example, "store.Save") {
		t.Errorf("entry = %+v", e)
	}
}

func TestCatalogSSE(t *testing.T) {
	e, ok := Lookup("sse")
	if !ok {
		t.Fatal("no sse entry")
	}
	for path, def := range map[string]string{"sse.keep-alive": "15s", "sse.max-streams": "10000", "sse.max-age": "5m"} {
		if k := key(t, e, path); k.Default != def {
			t.Errorf("%s default = %q", path, k.Default)
		}
	}
	if !strings.Contains(e.Example, "hub.Publish") || e.Wiring.Code != "sse.Module()" {
		t.Errorf("entry = %+v", e)
	}
}

func TestCatalogSSERelay(t *testing.T) {
	e, ok := Lookup("sse-relay")
	if !ok {
		t.Fatal("no sse-relay entry")
	}
	for path, def := range map[string]string{"sse.poll-interval": "1s", "sse.retention": "1m"} {
		if k := key(t, e, path); k.Default != def {
			t.Errorf("%s default = %q", path, k.Default)
		}
	}
	if !slices.Equal(e.Requires, []string{"sse"}) || e.Wiring.Code != "sse.Relay(db)" || e.Wiring.After != "Database" ||
		!strings.Contains(e.Example, "sse.Relay(db)") {
		t.Errorf("entry = %+v", e)
	}
}

func TestCatalogCompression(t *testing.T) {
	e, ok := Lookup("site")
	if !ok {
		t.Fatal("no site entry")
	}
	for path, def := range map[string]string{"server.compression.enabled": "true", "server.compression.min-size": "1024"} {
		if k := key(t, e, path); k.Default != def {
			t.Errorf("%s default = %q", path, k.Default)
		}
	}
}

func TestCatalogCache(t *testing.T) {
	e, ok := Lookup("cache")
	if !ok {
		t.Fatal("no cache entry")
	}
	if e.Category != "data" || e.Wiring.Kind != Snippet || !strings.Contains(e.Wiring.Code, "cache.New") ||
		!strings.Contains(e.Example, ".Get(") {
		t.Errorf("entry = %+v", e)
	}
}

// Keys from a struct of another package keep their doc, and the
// server.shutdown section is listed.
func TestKeysDocAcrossPackages(t *testing.T) {
	sec, _ := Lookup("security")
	for _, k := range sec.Keys {
		if k.Doc == "" {
			t.Errorf("security key %s has no doc", k.Path)
		}
	}
	server, _ := Lookup("server")
	if k := key(t, server, "server.shutdown.drain-delay"); k.Type != "duration" || k.Default != "0s" || k.Doc == "" {
		t.Errorf("drain-delay = %+v", k)
	}
	if k := key(t, server, "server.shutdown.timeout"); k.Default != "30s" {
		t.Errorf("timeout = %+v", k)
	}
}

// A description keeps the code blocks of the godoc, one line each and
// indented, and its paragraphs apart.
func TestDescriptionKeepsCode(t *testing.T) {
	m, _ := Lookup("mail")
	want := "\n\n\t//go:embed mail\n\tvar mailFiles embed.FS\n\n\ta.Install(mail.Module(mailFiles))\n"
	if !strings.Contains(m.Description, want) {
		t.Errorf("mail description = %q", m.Description)
	}
	if strings.Contains(m.Description, "\n\n\n") || strings.HasPrefix(m.Description, "\n") {
		t.Errorf("blank lines: %q", m.Description)
	}
}

// Code nested inside a code block keeps its own indentation.
func TestDescriptionKeepsNestedIndent(t *testing.T) {
	s, _ := Lookup("sse")
	if !strings.Contains(s.Description, "\n\t\tu, _ := security.CurrentUser(ctx)\n") {
		t.Errorf("sse description = %q", s.Description)
	}
}
