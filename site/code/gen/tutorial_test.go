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
