package main

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

// What step 2's page says the browser shows.
func TestBookList(t *testing.T) {
	base := tutorialtest.Start(t, wire, assets)
	code, body := tutorialtest.Get(t, base+"/")
	for _, want := range []string{"<h1>Bookshelf</h1>", "The Go Programming Language", "Alan A. A. Donovan", "<nav"} {
		if !strings.Contains(body, want) {
			t.Errorf("GET / = %d, lacks %q:\n%s", code, want, body)
		}
	}
}
