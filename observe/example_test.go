package observe_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"

	"github.com/smxgit/tenon/observe"
)

type pool struct{}

func (pool) CheckHealth(context.Context) error { return nil }

func ExampleHealth() {
	h := observe.NewHealth(slog.New(slog.DiscardHandler), 0)
	h.Add("db", pool{})

	mgmt := http.NewServeMux()
	mgmt.Handle("GET /livez", h.LivezHandler())
	mgmt.Handle("GET /readyz", h.ReadyzHandler())

	h.SetReady(true) // once every component has started
	rec := httptest.NewRecorder()
	mgmt.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
	fmt.Print(rec.Code, " ", rec.Body.String())
	// Output:
	// 200 {"status":"up","checks":[{"name":"db","status":"up"}]}
}
