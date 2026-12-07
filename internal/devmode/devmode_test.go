//go:build tenondev

package devmode

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// devSocket serves POST /mail on a unix socket and records what it gets.
func devSocket(t *testing.T, status int) (string, chan CapturedMail) {
	t.Helper()
	dir, err := os.MkdirTemp("", "dv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan CapturedMail, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m CapturedMail
		if r.Method != "POST" || r.URL.Path != "/mail" || json.UnmarshalRead(r.Body, &m) != nil {
			w.WriteHeader(400)
			return
		}
		got <- m
		w.WriteHeader(status)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock, got
}

func TestCaptureClient(t *testing.T) {
	sock, got := devSocket(t, 204)
	raw := []byte("Subject: hi\r\n\r\nbody")
	if err := Capture(sock)(context.Background(), "a@x.test", []string{"b@y.test"}, raw); err != nil {
		t.Fatal(err)
	}
	m := <-got
	if m.From != "a@x.test" || len(m.To) != 1 || m.To[0] != "b@y.test" || string(m.Raw) != string(raw) {
		t.Errorf("got %+v", m)
	}
	sock, _ = devSocket(t, 500)
	if err := Capture(sock)(context.Background(), "a@x.test", []string{"b@y.test"}, raw); err == nil {
		t.Error("500 is not an error")
	}
}

func TestMailPreviewAPI(t *testing.T) {
	h := API(Source{
		Routes: fixed(`[]`), Config: fixed(`[]`),
		MailNames: fixed(`[{"name":"welcome"}]`),
		MailPreview: func(name string) ([]byte, error) {
			if name != "welcome" {
				return nil, ErrNotFound
			}
			return []byte(`{"name":"welcome"}`), nil
		},
	})
	for _, c := range []struct {
		path string
		code int
		body string
	}{
		{"/_tenon/api/mail/preview", 200, `[{"name":"welcome"}]`},
		{"/_tenon/api/mail/preview/welcome", 200, `{"name":"welcome"}`},
		{"/_tenon/api/mail/preview/nope", 404, `{"error":"not found"}`},
	} {
		if res, body := serve(t, h, "GET", c.path); res.StatusCode != c.code || body != c.body {
			t.Errorf("%s = %d %q", c.path, res.StatusCode, body)
		}
	}
	h = API(Source{Routes: fixed(`[]`), Config: fixed(`[]`)})
	if res, body := serve(t, h, "GET", "/_tenon/api/mail/preview"); res.StatusCode != 404 || body != `{"error":"no mail"}` {
		t.Errorf("without mail = %d %q", res.StatusCode, body)
	}
}
