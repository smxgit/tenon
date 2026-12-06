//go:build tenondev

package devmode

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, h http.Handler, method, path string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	res := rec.Result()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func fixed(s string) func() ([]byte, error) {
	return func() ([]byte, error) { return []byte(s), nil }
}

func TestAPIServesSource(t *testing.T) {
	var ran bool
	h := API(Source{
		Routes:     fixed(`[{"pattern":"/a"}]`),
		Config:     fixed(`[{"key":"k"}]`),
		Migrations: func(context.Context) ([]byte, error) { return []byte(`[]`), nil },
		MigrateUp:  func(context.Context) ([]byte, error) { ran = true; return []byte(`{"applied":[]}`), nil },
	})
	for _, c := range []struct{ method, path, want string }{
		{"GET", "/_tenon/api/routes", `[{"pattern":"/a"}]`},
		{"GET", "/_tenon/api/config", `[{"key":"k"}]`},
		{"GET", "/_tenon/api/migrations", `[]`},
		{"POST", "/_tenon/api/migrations/up", `{"applied":[]}`},
	} {
		res, body := serve(t, h, c.method, c.path)
		if res.StatusCode != 200 || body != c.want {
			t.Errorf("%s %s = %d %q", c.method, c.path, res.StatusCode, body)
		}
		if res.Header.Get("Tenon-Devmode") != Marker || res.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s headers = %v", c.path, res.Header)
		}
	}
	if !ran {
		t.Error("MigrateUp not called")
	}
}

func TestAPINoDatabase(t *testing.T) {
	h := API(Source{Routes: fixed(`[]`), Config: fixed(`[]`)})
	for _, c := range []struct{ method, path string }{{"GET", "/_tenon/api/migrations"}, {"POST", "/_tenon/api/migrations/up"}} {
		res, body := serve(t, h, c.method, c.path)
		if res.StatusCode != 404 || body != `{"error":"no database"}` {
			t.Errorf("%s = %d %q", c.path, res.StatusCode, body)
		}
	}
}

func TestMigrateUpIsPostOnly(t *testing.T) {
	h := API(Source{Routes: fixed(`[]`), Config: fixed(`[]`), MigrateUp: func(context.Context) ([]byte, error) { return nil, nil }})
	if res, _ := serve(t, h, "GET", "/_tenon/api/migrations/up"); res.StatusCode != 405 {
		t.Errorf("GET migrations/up = %d", res.StatusCode)
	}
}

func TestAPIError(t *testing.T) {
	h := API(Source{Routes: func() ([]byte, error) { return nil, errors.New("boom <x>") }, Config: fixed(`[]`)})
	res, body := serve(t, h, "GET", "/_tenon/api/routes")
	if res.StatusCode != 500 || !strings.Contains(body, `"error":"boom`) {
		t.Errorf("= %d %q", res.StatusCode, body)
	}
}
