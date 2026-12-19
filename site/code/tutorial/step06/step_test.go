package main

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

// What step 6's page says: under htmx, adding and deleting answer a part
// of the page; without it, the forms still work.
func TestAddWithHTMX(t *testing.T) {
	base := tutorialtest.Start(t, wire, assets, "datasource.url=sqlite:"+filepath.Join(t.TempDir(), "b.db"))
	htmx := []string{"HX-Request", "true"}

	if _, body := tutorialtest.Get(t, base+"/"); !strings.Contains(body, `hx-post="/books"`) || !strings.Contains(body, `id="shelf"`) {
		t.Fatalf("the list page has no form:\n%s", body)
	}
	code, _, body := tutorialtest.Post(t, base+"/books", url.Values{"title": {"Dune"}, "author": {"Frank Herbert"}, "year": {"1965"}}, htmx...)
	if code != 200 || strings.Contains(body, "<html") || !strings.Contains(body, `id="shelf"`) || !strings.Contains(body, "Dune") {
		t.Fatalf("htmx add = %d:\n%s", code, body)
	}
	code, _, body = tutorialtest.Post(t, base+"/books", url.Values{"title": {""}, "author": {"Ann"}, "year": {"2000"}}, htmx...)
	if code != 422 || strings.Contains(body, "<html") || !strings.Contains(body, "is required") || !strings.Contains(body, "Dune") {
		t.Errorf("htmx invalid add = %d:\n%s", code, body)
	}
	code, _, body = tutorialtest.Post(t, base+"/books/1/delete", nil, htmx...)
	if code != 200 || strings.TrimSpace(body) != "" {
		t.Errorf("htmx delete = %d %q", code, body)
	}
	if _, body := tutorialtest.Get(t, base+"/"); strings.Contains(body, "Dune") {
		t.Errorf("the book is still there:\n%s", body)
	}
	// Without htmx: a redirect, as in step 4.
	if code, location, _ := tutorialtest.Post(t, base+"/books", url.Values{"title": {"Emma"}, "author": {"Jane Austen"}, "year": {"1815"}}); code != 303 || location != "/" {
		t.Errorf("plain add = %d %q", code, location)
	}
	_, body = tutorialtest.Get(t, base+"/")
	del := regexp.MustCompile(`action="(/books/\d+/delete)"`).FindStringSubmatch(body)
	if del == nil {
		t.Fatalf("no delete form:\n%s", body)
	}
	if code, location, _ := tutorialtest.Post(t, base+del[1], nil); code != 303 || location != "/" {
		t.Errorf("plain delete = %d %q", code, location)
	}
	if code, _, _ := tutorialtest.Post(t, base+"/books/99/delete", nil); code != 404 {
		t.Errorf("delete of a missing book = %d", code)
	}
}
