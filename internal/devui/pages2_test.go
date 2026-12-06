package devui

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/scaffold"
)

const migrationsJSON = `[{"version":1,"name":"create_notes","file":"0001_create_notes.up.sql","applied":true,"applied_at":"2026-12-06T10:00:00Z"},{"version":2,"name":"add_price","file":"0002_add_price.up.sql","applied":false}]`

func post(u *UI, path string, form url.Values) (int, string) {
	if form == nil {
		form = url.Values{}
	}
	form.Set("token", u.token)
	res := do(u, "POST", path, form, "Sec-Fetch-Site", "same-origin")
	return res.StatusCode, res.Header.Get("Location")
}

func TestDatabasePage(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{
		"migrations":         migrationsJSON,
		"POST migrations/up": `{"applied":["0002_add_price.up.sql"]}`,
	}}
	u := newUI(t, app)
	body := text(t, do(u, "GET", "/_tenon/database", nil))
	for _, want := range []string{"create_notes", "add_price", "1 pending", `action="/_tenon/database/migrate"`, u.token} {
		if !strings.Contains(body, want) {
			t.Errorf("database page lacks %q", want)
		}
	}
	code, loc := post(u, "/_tenon/database/migrate", nil)
	if code != 303 || loc != "/_tenon/database?applied=1" || len(app.posted) != 1 || app.posted[0] != "migrations/up" {
		t.Errorf("migrate: %d %q, posted %v", code, loc, app.posted)
	}
	if body := text(t, do(u, "GET", "/_tenon/database?applied=1", nil)); !strings.Contains(body, "Applied 1 migration.") {
		t.Error("no confirmation")
	}
}

func TestNoPendingNoButton(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{"migrations": `[{"version":1,"name":"create_notes","file":"0001_create_notes.up.sql","applied":true}]`}}
	if body := text(t, do(newUI(t, app), "GET", "/_tenon/database", nil)); strings.Contains(body, "<form") || !strings.Contains(body, "up to date") {
		t.Errorf("page:\n%s", body)
	}
}

func TestNoDatabase(t *testing.T) {
	body := text(t, do(newUI(t, &fakeApp{bodies: map[string]string{}}), "GET", "/_tenon/database", nil))
	if !strings.Contains(body, "This application has no database") || strings.Contains(body, "<form") {
		t.Errorf("page:\n%s", body)
	}
}

func TestMigrateFailureShown(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{"migrations": migrationsJSON}}
	u := newUI(t, app)
	res := do(u, "POST", "/_tenon/database/migrate", url.Values{"token": {u.token}}, "Sec-Fetch-Site", "same-origin")
	if body := text(t, res); res.StatusCode != 200 || !strings.Contains(body, "no database") {
		t.Errorf("= %d\n%s", res.StatusCode, body)
	}
}

func TestModulesPage(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "notes")
	if _, err := scaffold.Write(scaffold.Options{Dir: dir, Module: "example.com/notes", TenonVersion: "v0.8.0", DB: "sqlite"}); err != nil {
		t.Fatal(err)
	}
	app := &fakeApp{bodies: map[string]string{"config": `[{"key":"datasource.url","value":"sqlite:notes.db","origin":"application-dev.yaml:2:8"}]`}}
	u := New(Options{Name: "notes", Addr: "localhost:8080", Dir: dir, Pkg: ".", App: app})
	body := text(t, do(u, "GET", "/_tenon/modules", nil))
	installed, rest, ok := strings.Cut(body, "All modules")
	if !ok || !strings.Contains(installed, "sqlite") || !strings.Contains(rest, "passkeys") {
		t.Errorf("modules page:\n%s", body)
	}
	body = text(t, do(u, "GET", "/_tenon/modules/sqlite", nil))
	for _, want := range []string{"datasource.url", "sqlite:notes.db", "application-dev.yaml:2:8", "sqlite.Driver()", "datasource.max-open-conns"} {
		if !strings.Contains(body, want) {
			t.Errorf("sqlite page lacks %q", want)
		}
	}
	if res := do(u, "GET", "/_tenon/modules/nope", nil); res.StatusCode != 404 {
		t.Errorf("unknown module = %d", res.StatusCode)
	}
}

func TestAuditPage(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	u := New(Options{Name: "notes", Addr: "localhost:8080", App: &fakeApp{}, Audit: func(ctx context.Context) (string, error) {
		started <- struct{}{}
		<-release
		return "ok  3 checks <b>", nil
	}})
	if body := text(t, do(u, "GET", "/_tenon/audit", nil)); !strings.Contains(body, "Run the audit") {
		t.Error("no run button")
	}
	done := make(chan int)
	go func() { code, _ := post(u, "/_tenon/audit", nil); done <- code }()
	select {
	case <-started:
	case code := <-done:
		t.Fatalf("audit did not run: %d", code)
	}
	if code, _ := post(u, "/_tenon/audit", nil); code != 409 {
		t.Errorf("second run = %d, want 409", code)
	}
	close(release)
	select {
	case code := <-done:
		if code != 303 {
			t.Errorf("run = %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("audit never finished")
	}
	body := text(t, do(u, "GET", "/_tenon/audit", nil))
	if !strings.Contains(body, "ok  3 checks &lt;b&gt;") {
		t.Errorf("report missing:\n%s", body)
	}
}

func TestAuditUnavailable(t *testing.T) {
	if body := text(t, do(newUI(t, nil), "GET", "/_tenon/audit", nil)); !strings.Contains(body, "not available") {
		t.Error("no unavailable notice")
	}
}
