package main

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

// What step 3's page says the browser shows.
func TestBookPage(t *testing.T) {
	base := tutorialtest.Start(t, wire, assets)
	if code, body := tutorialtest.Get(t, base+"/"); code != 200 || !strings.Contains(body, `href="/books/1"`) {
		t.Errorf("GET / = %d, no link to the first book:\n%s", code, body)
	}
	code, body := tutorialtest.Get(t, base+"/books/1")
	if code != 200 || !strings.Contains(body, "The Go Programming Language") || !strings.Contains(body, "Alan A. A. Donovan") {
		t.Errorf("GET /books/1 = %d:\n%s", code, body)
	}
	if code, _ := tutorialtest.Get(t, base+"/books/99"); code != 404 {
		t.Errorf("GET /books/99 = %d, want 404", code)
	}
	if code, _ := tutorialtest.Get(t, base+"/books/abc"); code != 404 {
		t.Errorf("GET /books/abc = %d, want 404", code)
	}
	code, body = tutorialtest.Get(t, base+"/api/books")
	var books []Book
	if err := json.Unmarshal([]byte(body), &books); code != 200 || err != nil || len(books) != 3 || books[0].Title != "The Go Programming Language" {
		t.Errorf("GET /api/books = %d %v:\n%s", code, err, body)
	}
}
