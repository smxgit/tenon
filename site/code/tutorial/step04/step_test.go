package main

import (
	"net/url"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

// What step 4's page says the browser shows.
func TestAddBook(t *testing.T) {
	base := tutorialtest.Start(t, wire, assets)
	if code, body := tutorialtest.Get(t, base+"/books/new"); code != 200 || !strings.Contains(body, `<form method="post" action="/books"`) {
		t.Fatalf("GET /books/new = %d:\n%s", code, body)
	}
	// An empty title: the form again, with the error and what was typed.
	code, _, body := tutorialtest.Post(t, base+"/books", url.Values{"title": {"  "}, "author": {"Ann"}, "year": {"2020"}})
	if code != 422 || !strings.Contains(body, "is required") || !strings.Contains(body, `value="Ann"`) {
		t.Errorf("empty title = %d:\n%s", code, body)
	}
	code, _, body = tutorialtest.Post(t, base+"/books", url.Values{"title": {"Old"}, "author": {"Ann"}, "year": {"1200"}})
	if code != 422 || !strings.Contains(body, "must be between 1450 and 2100") {
		t.Errorf("year 1200 = %d:\n%s", code, body)
	}
	code, location, _ := tutorialtest.Post(t, base+"/books", url.Values{"title": {"Dune"}, "author": {"Frank Herbert"}, "year": {"1965"}})
	if code != 303 || location != "/" {
		t.Fatalf("valid book = %d, Location %q", code, location)
	}
	if _, body := tutorialtest.Get(t, base+"/"); !strings.Contains(body, "Dune") || !strings.Contains(body, `href="/books/4"`) {
		t.Errorf("the list lacks the new book:\n%s", body)
	}
}
