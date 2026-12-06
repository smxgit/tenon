package devui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestStatusErrorShown(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{}}
	u := newUI(t, &statusApp{fakeApp: app, code: 500, body: "migration status: connection refused"})
	for _, path := range []string{"/_tenon/routes", "/_tenon/config", "/_tenon/database"} {
		body := text(t, do(u, "GET", path, nil))
		if !strings.Contains(body, "500") || !strings.Contains(body, "connection refused") {
			t.Errorf("%s hides the error:\n%s", path, body)
		}
		if strings.Contains(body, "No migrations yet") {
			t.Errorf("%s says no migrations", path)
		}
	}
}

func TestNoDevAPI(t *testing.T) {
	u := newUI(t, &statusApp{fakeApp: &fakeApp{}, code: 404, body: "404 page not found\n"})
	body := text(t, do(u, "GET", "/_tenon/database", nil))
	if strings.Contains(body, "has no database") || !strings.Contains(body, "no dev API") {
		t.Errorf("database page:\n%s", body)
	}
}

// statusApp answers code and body to every GET.
type statusApp struct {
	*fakeApp
	code int
	body string
}

func (s *statusApp) Get(context.Context, string) ([]byte, error) {
	return nil, &StatusError{Code: s.code, Body: s.body}
}

func TestTopBarAddress(t *testing.T) {
	if body := text(t, do(newUI(t, nil), "GET", "/_tenon/", nil)); !strings.Contains(body, "localhost:8080") {
		t.Error("no address in the top bar")
	}
}

func TestFilters(t *testing.T) {
	u := newUI(t, nil)
	for _, path := range []string{"/_tenon/routes", "/_tenon/config"} {
		if body := text(t, do(u, "GET", path, nil)); !strings.Contains(body, `type="search"`) || !strings.Contains(body, "data-filter") {
			t.Errorf("%s has no filter", path)
		}
	}
	if js := text(t, do(u, "GET", "/_tenon/ui/live.js", nil)); !strings.Contains(js, "data-filter") {
		t.Error("live.js does not filter")
	}
}

func TestDatabaseShowsDataSource(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{"migrations": migrationsJSON, "config": `[{"key":"datasource.url","value":"******","origin":"env TENON_DATASOURCE_URL","secret":true}]`}}
	body := text(t, do(newUI(t, app), "GET", "/_tenon/database", nil))
	for _, want := range []string{"datasource.url", "******", "env TENON_DATASOURCE_URL"} {
		if !strings.Contains(body, want) {
			t.Errorf("database page lacks %q", want)
		}
	}
}

func TestOverviewPending(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{"routes": routesJSON, "config": configJSON, "migrations": migrationsJSON}}
	if body := text(t, do(newUI(t, app), "GET", "/_tenon/", nil)); !strings.Contains(body, "1 pending migration") {
		t.Errorf("overview:\n%s", body)
	}
}

// The page's live reload may cancel the POST; the audit still finishes.
func TestAuditSurvivesCanceledRequest(t *testing.T) {
	var ctxErr error
	u := New(Options{Name: "n", Addr: "localhost:8080", App: &fakeApp{}, Audit: func(ctx context.Context) (string, error) {
		ctxErr = ctx.Err()
		return "done", nil
	}})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := httptest.NewRequestWithContext(ctx, "POST", "http://localhost:8080/_tenon/audit", strings.NewReader(url.Values{"token": {u.token}}.Encode()))
	r.RemoteAddr = "127.0.0.1:1"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := httptest.NewRecorder()
	u.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther || ctxErr != nil {
		t.Errorf("code %d, audit context %v", w.Code, ctxErr)
	}
}
