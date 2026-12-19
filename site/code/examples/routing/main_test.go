package main

import (
	"net/url"
	"strings"
	"testing"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/site/code/sitetest"
	"github.com/smxgit/tenon/web"
)

func start(t *testing.T) string {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL
}

// Path and query inputs, and what a wrong one gives.
func TestInputs(t *testing.T) {
	base := start(t)
	for _, tc := range []struct {
		path string
		code int
		body string
	}{
		{"/notes/1", 200, `{"id":1,"text":"Buy tea"}`},
		{"/notes/99", 404, "no such note"},
		{"/notes/abc", 404, ""},
		{"/notes?q=TEA", 200, `[{"id":1,"text":"Buy tea"}]`},
		{"/notes?page=2", 200, `[]`},
		{"/notes?page=0", 422, `{"field":"page","message":"at least 1"}`},
		{"/notes?page=two", 422, `{"field":"page","message":"must be an integer"}`},
		{"/api/v1/notes?q=ada", 200, `[{"id":2,"text":"Call Ada"}]`},
	} {
		code, body := sitetest.Get(t, base+tc.path)
		if code != tc.code || !strings.Contains(body, tc.body) {
			t.Errorf("GET %s = %d %s, want %d %s", tc.path, code, body, tc.code, tc.body)
		}
	}
}

// A form input, its validation, and the redirect.
func TestCreate(t *testing.T) {
	base := start(t)
	code, _, body := sitetest.Post(t, base+"/notes", url.Values{"text": {"  "}})
	if code != 422 || !strings.Contains(body, "the request has invalid fields") {
		t.Errorf("empty note = %d %s", code, body)
	}
	code, location, _ := sitetest.Post(t, base+"/notes", url.Values{"text": {"Water the plants"}})
	if code != 303 || location != "/notes/3" {
		t.Errorf("create = %d %s", code, location)
	}
	if code, _ := sitetest.Get(t, base+"/notes/3"); code != 200 {
		t.Errorf("the new note = %d", code)
	}
}

// Only the declared methods answer.
func TestMethodNotAllowed(t *testing.T) {
	base := start(t)
	r := sitetest.Send(t, "DELETE", base+"/notes/1", "", "")
	if r.Status != 405 || !strings.Contains(r.Header.Get("Allow"), "GET") {
		t.Errorf("DELETE /notes/1 = %d, Allow %q", r.Status, r.Header.Get("Allow"))
	}
}

// The controller's routes, behind the rule given to Mount.
func TestController(t *testing.T) {
	base := start(t)
	if code, body := sitetest.Get(t, base+"/admin/stats"); code != 403 || !strings.Contains(body, "admins only") {
		t.Errorf("without the key = %d %s", code, body)
	}
	if code, body := sitetest.Get(t, base+"/admin/stats", "X-Admin-Key", "let-me-in"); code != 200 || strings.TrimSpace(body) != `{"notes":2}` {
		t.Errorf("with the key = %d %s", code, body)
	}
	if code, _, _ := sitetest.Post(t, base+"/admin/notes/1/delete", nil, "X-Admin-Key", "let-me-in"); code != 204 {
		t.Errorf("delete = %d", code)
	}
}

// Without a.Access, a route that declares no rule stops the start.
func TestNoAccessRule(t *testing.T) {
	_, err := sitetest.Launch(t, func(a *tenon.App) error {
		a.GET("/notes", newNotes().List)
		return nil
	}, sitetest.Options{})
	if err == nil || !strings.Contains(err.Error(), "declares no access rule") {
		t.Fatalf("err = %v", err)
	}
	t.Log(err)
	_ = web.Public
}
