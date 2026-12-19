package main

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

func signUp(t *testing.T, base string, b *tutorialtest.Browser, email string) {
	t.Helper()
	code, location, body := b.Post(t, base+"/signup", url.Values{"email": {email}, "password": {"correct horse battery"}})
	if code != 303 || location != "/" {
		t.Fatalf("sign up %s = %d %q:\n%s", email, code, location, body)
	}
}

// What step 7's page says: the shelf needs an account; who added a book
// shows, and only they can delete it.
func TestAccounts(t *testing.T) {
	base := tutorialtest.Start(t, wire, assets, "datasource.url=sqlite:"+filepath.Join(t.TempDir(), "b.db"))
	ada, bob := tutorialtest.NewBrowser(t), tutorialtest.NewBrowser(t)

	code, body := ada.Get(t, base+"/")
	if code != 401 || !strings.Contains(body, `href="/login"`) || !strings.Contains(body, `href="/signup"`) {
		t.Fatalf("logged out GET / = %d:\n%s", code, body)
	}
	if code, _ := ada.Get(t, base+"/login"); code != 200 {
		t.Errorf("GET /login = %d", code)
	}
	if code, _, body := ada.Post(t, base+"/signup", url.Values{"email": {"ada@example.com"}, "password": {"short"}}); code != 422 || !strings.Contains(body, "at least 12 characters") {
		t.Errorf("short password = %d:\n%s", code, body)
	}
	signUp(t, base, ada, "ada@example.com")
	if code, _, body := bob.Post(t, base+"/signup", url.Values{"email": {"Ada@Example.com"}, "password": {"another long one"}}); code != 422 || !strings.Contains(body, "already registered") {
		t.Errorf("same email = %d:\n%s", code, body)
	}
	code, body = ada.Get(t, base+"/")
	if code != 200 || !strings.Contains(body, "ada@example.com") {
		t.Fatalf("logged in GET / = %d:\n%s", code, body)
	}
	if code, _, _ := ada.Post(t, base+"/books", url.Values{"title": {"Dune"}, "author": {"Frank Herbert"}, "year": {"1965"}}); code != 303 {
		t.Fatalf("add = %d", code)
	}
	signUp(t, base, bob, "bob@example.com")
	_, body = bob.Get(t, base+"/")
	if !strings.Contains(body, "added by ada@example.com") {
		t.Errorf("bob does not see who added Dune:\n%s", body)
	}
	del := regexp.MustCompile(`action="(/books/\d+/delete)"`).FindStringSubmatch(body)
	if del != nil {
		t.Errorf("bob is offered to delete ada's book:\n%s", body)
	}
	if code, _, _ := bob.Post(t, base+"/books/1/delete", nil); code != 403 {
		t.Errorf("bob deletes ada's book = %d, want 403", code)
	}
	// Log out, then in again with a wrong and a right password.
	if code, location, _ := ada.Post(t, base+"/logout", nil); code != 303 || location != "/login" {
		t.Errorf("logout = %d %q", code, location)
	}
	if code, _ := ada.Get(t, base+"/"); code != 401 {
		t.Errorf("after logout GET / = %d", code)
	}
	if code, _, body := ada.Post(t, base+"/login", url.Values{"email": {"ada@example.com"}, "password": {"wrong password!"}}); code != 401 || !strings.Contains(body, "invalid login or password") || !strings.Contains(body, `value="ada@example.com"`) {
		t.Errorf("wrong password = %d:\n%s", code, body)
	}
	if code, location, _ := ada.Post(t, base+"/login", url.Values{"email": {"ada@example.com"}, "password": {"correct horse battery"}}); code != 303 || location != "/" {
		t.Errorf("login = %d %q", code, location)
	}
	if code, _, _ := ada.Post(t, base+"/books/1/delete", nil); code != 303 {
		t.Errorf("ada deletes her book = %d", code)
	}
}
