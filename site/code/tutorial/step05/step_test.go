package main

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

// What step 5's page says: the shelf starts empty, and books stay after a
// restart.
func TestBooksPersist(t *testing.T) {
	db := "datasource.url=sqlite:" + filepath.Join(t.TempDir(), "books.db")
	t.Run("first run", func(t *testing.T) {
		base := tutorialtest.Start(t, wire, assets, db)
		if _, body := tutorialtest.Get(t, base+"/"); !strings.Contains(body, "No books yet") {
			t.Errorf("empty shelf:\n%s", body)
		}
		for _, title := range []string{"Dune", "Learning Go"} {
			if code, _, body := tutorialtest.Post(t, base+"/books", url.Values{"title": {title}, "author": {"Someone"}, "year": {"1965"}}); code != 303 {
				t.Fatalf("add %s = %d:\n%s", title, code, body)
			}
		}
	})
	t.Run("after a restart", func(t *testing.T) {
		base := tutorialtest.Start(t, wire, assets, db)
		_, body := tutorialtest.Get(t, base+"/")
		dune, learning := strings.Index(body, "Dune"), strings.Index(body, "Learning Go")
		if dune < 0 || learning < 0 || learning > dune {
			t.Errorf("want both books, newest first:\n%s", body)
		}
		if code, body := tutorialtest.Get(t, base+"/books/1"); code != 200 || !strings.Contains(body, "Dune") {
			t.Errorf("GET /books/1 = %d:\n%s", code, body)
		}
		if code, _ := tutorialtest.Get(t, base+"/books/99"); code != 404 {
			t.Errorf("GET /books/99 = %d", code)
		}
	})
	// The tests never write a database next to the code.
	if _, err := os.Stat("bookshelf.db"); err == nil {
		t.Error("bookshelf.db written in the package")
	}
}
