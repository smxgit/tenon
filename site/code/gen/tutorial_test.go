package main

import (
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestTutorialChanges(t *testing.T) {
	site := fstest.MapFS{
		"code/tutorial/step01/main.go":         {Data: []byte("a")},
		"code/tutorial/step01/views.templ":     {Data: []byte("v")},
		"code/tutorial/step02/main.go":         {Data: []byte("b")},
		"code/tutorial/step02/views.templ":     {Data: []byte("v")},
		"code/tutorial/step02/books.go":        {Data: []byte("c")},
		"code/tutorial/step02/views_templ.go":  {Data: []byte("generated")},
		"code/tutorial/step02/zz_tenon_gen.go": {Data: []byte("generated")},
		"code/tutorial/step02/step_test.go":    {Data: []byte("the site's own test")},
	}
	got, err := TutorialChanges(site)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"books.go", "main.go"}; !slices.Equal(got["02"], want) {
		t.Errorf("changes of step 02 = %v, want %v", got["02"], want)
	}
}

// Every file a step changes is shown on its page, so a reader who types
// the pages gets the step's code.
func TestEveryChangeShown(t *testing.T) {
	site := fstest.MapFS{
		"code/tutorial/step01/main.go":      {Data: []byte("a")},
		"code/tutorial/step02/main.go":      {Data: []byte("b")},
		"code/tutorial/step02/main_test.go": {Data: []byte("t")},
		"tutorial/02-first-page.md":         {Data: []byte("<<< @/code/tutorial/step02/main.go#routes\n")},
	}
	missing, err := UnshownChanges(site)
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || !strings.Contains(missing[0], "step02/main_test.go") {
		t.Errorf("missing = %v", missing)
	}
	missing, err = UnshownChanges(os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range missing {
		t.Error(m)
	}
}

// A file the reader creates, and a templ file whose imports change, are
// first shown whole (or from a head region), in English and French:
// a snippet without its package line and imports does not compile.
func TestNewFilesShownWhole(t *testing.T) {
	site := fstest.MapFS{
		"code/tutorial/step01/views.templ": {Data: []byte("package main\n\ntempl a() {}\n")},
		"code/tutorial/step02/views.templ": {Data: []byte("package main\n\nimport \"strconv\"\n\ntempl a() {}\n")},
		"code/tutorial/step02/books.go":    {Data: []byte("package main\n\ntype Book struct{}\n")},
		"code/tutorial/step02/shelf.go":    {Data: []byte("package main\n")},
		"tutorial/02-first-page.md": {Data: []byte("<<< @/code/tutorial/step02/books.go#book\n<<< @/code/tutorial/step02/books.go\n" +
			"<<< @/code/tutorial/step02/views.templ#list\n<<< @/code/tutorial/step02/shelf.go{go}\n")},
		"fr/tutorial/02-first-page.md": {Data: []byte("<<< @/code/tutorial/step02/books.go\n<<< @/code/tutorial/step02/views.templ#head\n" +
			"<<< @/code/tutorial/step02/shelf.go#x\n")},
	}
	got, err := PartialStarts(site)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"fr/tutorial/02-first-page.md first shows step02/shelf.go from region #x, not whole",
		"tutorial/02-first-page.md first shows step02/books.go from region #book, not whole",
		"tutorial/02-first-page.md first shows step02/views.templ from region #list, not whole",
	}
	if !slices.Equal(got, want) {
		t.Errorf("PartialStarts =\n%q\nwant\n%q", got, want)
	}
	got, err = PartialStarts(os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range got {
		t.Error(m)
	}
}

// A French page includes the same code as its English page.
func TestIncludeParity(t *testing.T) {
	site := fstest.MapFS{
		"guide/app.md":        {Data: []byte("<<< @/code/examples/app/main.go#main\n<<< @/code/examples/app/main.go\n")},
		"fr/guide/app.md":     {Data: []byte("<<< @/code/examples/app/main.go#main\n")},
		"tutorial/01-a.md":    {Data: []byte("<<< @/code/tutorial/step01/main.go\n")},
		"fr/tutorial/01-a.md": {Data: []byte("<<< @/code/tutorial/step01/main.go\n")},
		"go/tests.md":         {Data: []byte("text\n")},
	}
	got, err := IncludeDrift(site)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"fr/go/tests.md is missing",
		"fr/guide/app.md lacks <<< @/code/examples/app/main.go",
	}
	if !slices.Equal(got, want) {
		t.Errorf("IncludeDrift =\n%q\nwant\n%q", got, want)
	}
	got, err = IncludeDrift(os.DirFS("../.."))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range got {
		t.Error(m)
	}
}
