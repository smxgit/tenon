package main

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

// What step 9's page says: when someone adds a book, the pages others
// have open are told, and reload their list.
func TestNewBookEvent(t *testing.T) {
	dir := t.TempDir()
	base := tutorialtest.Start(t, wire, assets,
		"datasource.url=sqlite:"+filepath.Join(dir, "b.db"), "files.dir="+filepath.Join(dir, "files"))
	ada, bob := tutorialtest.NewBrowser(t), tutorialtest.NewBrowser(t)
	for b, email := range map[*tutorialtest.Browser]string{ada: "ada@example.com", bob: "bob@example.com"} {
		if code, _, body := b.Post(t, base+"/signup", url.Values{"email": {email}, "password": {"correct horse battery"}}); code != 303 {
			t.Fatalf("sign up %s = %d:\n%s", email, code, body)
		}
	}
	_, page := bob.Get(t, base+"/")
	if !strings.Contains(page, `hx-sse:connect="/events"`) || !strings.Contains(page, `hx-trigger="books-changed from:body"`) {
		t.Fatalf("the list page does not listen:\n%s", page)
	}
	if code, _ := tutorialtest.Get(t, base+"/events"); code != 401 {
		t.Errorf("logged-out stream = %d, want 401", code)
	}
	lines := bob.Stream(t, base+"/events")
	if code, _, _ := ada.PostMultipart(t, base+"/books", url.Values{"title": {"Dune"}, "author": {"Frank Herbert"}, "year": {"1965"}}, nil); code != 303 {
		t.Fatalf("add = %d", code)
	}
	timeout := time.After(5 * time.Second)
	for got := false; !got; {
		select {
		case l, ok := <-lines:
			if !ok {
				t.Fatal("the stream closed")
			}
			got = l == "event: books-changed"
		case <-timeout:
			t.Fatal("no books-changed event within 5s")
		}
	}
	code, list := bob.Get(t, base+"/books/list", "HX-Request", "true")
	if code != 200 || !strings.Contains(list, "Dune") || strings.Contains(list, "<html") || strings.Contains(list, "Delete") {
		t.Errorf("bob's list = %d:\n%s", code, list)
	}
}
