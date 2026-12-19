package main

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"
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
}

func TestStubs(t *testing.T) {
	site := fstest.MapFS{
		"index.md": {}, "fr/index.md": {},
		"guide/a.md": {}, "guide/b.md": {}, "fr/guide/a.md": {},
		"code/README.md": {}, "node_modules/x/y.md": {}, "README.md": {},
		".vitepress/x.md": {}, "public/z.md": {},
	}
	stubs, err := Stubs(site, "reference/cli.md")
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
	_ = os.Stderr
}
