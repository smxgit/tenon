package main

import (
	"strings"
	"testing"
	"testing/fstest"

	"github.com/smxgit/tenon/internal/catalog"
)

func page(t *testing.T, files map[string][]byte, path string) string {
	t.Helper()
	b, ok := files[path]
	if !ok {
		t.Fatalf("no %s", path)
	}
	return string(b)
}

const topHelp = `Usage: tenon <command> [arguments]

Commands:
  add       add a module
  new app   create a new application
  version   print the version

Run "tenon <command> -h" for the options of a command.
`

func fakeHelp(args ...string) (string, error) {
	if len(args) == 1 {
		return topHelp, nil
	}
	return "Usage: tenon " + strings.Join(args[:len(args)-1], " ") + " [options]\n", nil
}

func TestConfigurationReference(t *testing.T) {
	files, err := Reference(fakeHelp)
	if err != nil {
		t.Fatal(err)
	}
	p := page(t, files, "reference/configuration.md")
	for _, want := range []string{
		"| Key | Type | Default | Description |",
		"## sse", "`sse.max-streams`",
		"`server.compression.min-size` | int | `1024` |",
		"(secret)",
		generatedMark, "::: v-pre", "The same keys as [",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("configuration.md lacks %q", want)
		}
	}
}

func TestConfigurationOnce(t *testing.T) {
	files, _ := Reference(fakeHelp)
	if n := strings.Count(page(t, files, "reference/configuration.md"), "`datasource.url`"); n != 1 {
		t.Errorf("datasource.url listed %d times", n)
	}
}

func TestModulesReference(t *testing.T) {
	files, _ := Reference(fakeHelp)
	p := page(t, files, "reference/modules.md")
	for _, want := range []string{"## messaging", "### mail", "tenon add mail", "### server", "Built in"} {
		if !strings.Contains(p, want) {
			t.Errorf("modules.md lacks %q", want)
		}
	}
	if strings.Contains(p, "tenon add server") {
		t.Error("a built-in module has an add command")
	}
}

func TestCLIReference(t *testing.T) {
	files, _ := Reference(fakeHelp)
	p := page(t, files, "reference/cli.md")
	add, app, ver := strings.Index(p, "## tenon add"), strings.Index(p, "## tenon new app"), strings.Index(p, "## tenon version")
	if add < 0 || app < add || ver < app {
		t.Fatalf("sections out of order:\n%s", p)
	}
	if !strings.Contains(p, "Usage: tenon new app [options]") || !strings.Contains(p, "create a new application") {
		t.Errorf("cli.md:\n%s", p)
	}
	// tenon version prints the version of the binary gen built, which
	// is not Tenon's: the page keeps the purpose only.
	if v := p[ver:]; strings.Contains(v, "```") {
		t.Errorf("version section:\n%s", v)
	}
}

func TestStubs(t *testing.T) {
	site := fstest.MapFS{
		"index.md": {}, "fr/index.md": {},
		"guide/a.md": {}, "guide/b.md": {}, "fr/guide/a.md": {},
		"code/README.md": {}, "node_modules/x/y.md": {}, "README.md": {},
		".vitepress/x.md": {}, "public/z.md": {},
	}
	stubs, _, err := Stubs(site, "reference/cli.md")
	if err != nil {
		t.Fatal(err)
	}
	if len(stubs) != 2 {
		t.Fatalf("stubs: %v", keys(stubs))
	}
	b := page(t, stubs, "fr/guide/b.md")
	if !strings.Contains(b, "<!--@include: @/guide/b.md-->") || !strings.Contains(b, "pas encore traduite") {
		t.Errorf("stub:\n%s", b)
	}
	page(t, stubs, "fr/reference/cli.md")
}

func keys(m map[string][]byte) []string {
	var k []string
	for p := range m {
		k = append(k, p)
	}
	return k
}

// The committed pages are what gen writes.
func TestUpToDate(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the tenon command")
	}
	diffs, err := check("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range diffs {
		t.Errorf("%s is out of date: cd site/code && go run ./gen", d)
	}
}

// Text from the catalog or the CLI never reaches the page as HTML.
func TestEscaped(t *testing.T) {
	entries := []catalog.Entry{{Name: "x", Category: "web", Summary: "Adds <b>bold claims.",
		Wiring: catalog.Wiring{Kind: catalog.Install},
		Keys:   []catalog.Key{{Path: "x.y", Type: "string", Doc: "A <tag>."}}}}
	for name, p := range map[string]string{"modules": string(modulesPage(entries)), "configuration": string(configurationPage(entries))} {
		if strings.Contains(p, "<b>") || strings.Contains(p, "<tag>") || !strings.Contains(p, "&lt;b&gt;") {
			t.Errorf("%s:\n%s", name, p)
		}
	}
	help := func(args ...string) (string, error) {
		if len(args) == 1 {
			return "Commands:\n  add       add a <module>\n", nil
		}
		return "Usage", nil
	}
	cli, _ := cliPage(help)
	if strings.Contains(string(cli), "<module>") {
		t.Errorf("cli:\n%s", cli)
	}
}

// A stub gen wrote is rewritten, and removed with its English page; a
// translated page is left alone.
func TestStubsLifecycle(t *testing.T) {
	site := fstest.MapFS{
		"guide/a.md":    {},
		"fr/guide/a.md": {Data: []byte(generatedMark + "\nold notice\n")},
		"fr/guide/b.md": {Data: []byte(generatedMark + "\nstub of a page that is gone\n")},
		"guide/c.md":    {},
		"fr/guide/c.md": {Data: []byte("# Traduit\n")},
	}
	stubs, remove, err := Stubs(site)
	if err != nil {
		t.Fatal(err)
	}
	if string(stubs["fr/guide/a.md"]) == generatedMark+"\nold notice\n" || !strings.Contains(string(stubs["fr/guide/a.md"]), "@/guide/a.md") {
		t.Errorf("a not rewritten: %q", stubs["fr/guide/a.md"])
	}
	if _, ok := stubs["fr/guide/c.md"]; ok {
		t.Error("a translated page was overwritten")
	}
	if len(remove) != 1 || remove[0] != "fr/guide/b.md" {
		t.Errorf("remove = %v", remove)
	}
}
