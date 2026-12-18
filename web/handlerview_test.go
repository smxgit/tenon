package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// rawView is a View that writes its own response.
type rawView struct{}

func (rawView) Render(context.Context, io.Writer) error { return errors.New("served, not rendered") }

func (rawView) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("X-Raw", "yes")
	w.WriteHeader(207)
	io.WriteString(w, "raw body")
}

func TestHandlerView(t *testing.T) {
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	layout := Layout(func(v View) View { return text("LAYOUT") })
	r.GET("/raw", func(ctx context.Context, _ NoInput) (View, error) {
		SetHeader(ctx, "X-Set", "kept")
		return rawView{}, nil
	}, Public(), layout)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/raw", nil))
	if w.Code != 207 || w.Body.String() != "raw body" || w.Header().Get("X-Raw") != "yes" || w.Header().Get("X-Set") != "kept" {
		t.Errorf("response = %d %q %v", w.Code, w.Body, w.Header())
	}
	if strings.Contains(w.Body.String(), "LAYOUT") {
		t.Error("the layout wrapped a served view")
	}
}
