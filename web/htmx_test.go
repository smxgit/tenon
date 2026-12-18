package web

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/assets/htmx"
)

func TestHTMXAsset(t *testing.T) {
	if !regexp.MustCompile(`^/_assets/htmx-4\.0\.2\.[0-9a-f]{12}\.min\.js$`).MatchString(HTMXPath()) {
		t.Fatalf("HTMXPath = %q", HTMXPath())
	}

	r, _ := newTestRouter(t)
	r.Group("/", Public()).GET("/", func(context.Context, NoInput) (View, error) { return text("x"), nil })

	rec := do(r, "GET", HTMXPath(), "")
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), htmx.Script) {
		t.Fatalf("GET = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	h := rec.Header()
	if h.Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		h.Get("Content-Type") != "text/javascript; charset=utf-8" || h.Get("ETag") == "" ||
		h.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers = %v", h)
	}

	rec = do(r, "GET", HTMXPath(), "", "Accept-Encoding", "br, gzip;q=0.8")
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip not used: %v", rec.Header())
	}
	zr, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	plain, _ := io.ReadAll(zr)
	if !bytes.Equal(plain, htmx.Script) || rec.Body.Len() >= len(htmx.Script) {
		t.Fatalf("gzip body: %d plain bytes", len(plain))
	}

	if rec := do(r, "GET", HTMXPath(), "", "Accept-Encoding", "gzip;q=0"); rec.Header().Get("Content-Encoding") != "" {
		t.Fatal("gzip used despite q=0")
	}
	if rec := do(r, "GET", HTMXPath(), "", "If-None-Match", h.Get("ETag")); rec.Code != 304 || rec.Body.Len() != 0 {
		t.Fatalf("conditional GET = %d", rec.Code)
	}
	if rec := do(r, "HEAD", HTMXPath(), ""); rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatalf("HEAD = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if rec := do(r, "GET", "/_assets/htmx-0.0.0.000000000000.min.js", ""); rec.Code != 404 {
		t.Fatalf("other version = %d", rec.Code)
	}
}

func TestHTMXNotServedWithoutPages(t *testing.T) {
	r, _ := newTestRouter(t)
	r.Group("/api", Public()).GET("/x", func(context.Context, NoInput) (int, error) { return 1, nil })
	if rec := do(r, "GET", HTMXPath(), ""); rec.Code != 404 {
		t.Fatalf("htmx served by an API-only router: %d", rec.Code)
	}
}

func TestFragmentDecision(t *testing.T) {
	r, _ := newTestRouter(t)
	r.Group("/", Public(), Layout(layout)).GET("/p", func(context.Context, NoInput) (View, error) { return text("p"), nil })
	tests := []struct {
		name string
		hdr  []string
		want string
	}{
		{"browser", nil, "<main>p</main>"},
		{"htmx partial", []string{"HX-Request", "true", "HX-Request-Type", "partial"}, "p"},
		{"htmx without type (htmx 2)", []string{"HX-Request", "true"}, "p"},
		{"htmx full (boost, hx-select)", []string{"HX-Request", "true", "HX-Request-Type", "full"}, "<main>p</main>"},
		{"history restore", []string{"HX-Request", "true", "HX-History-Restore-Request", "true"}, "<main>p</main>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := do(r, "GET", "/p", "", tt.hdr...).Body.String(); got != tt.want {
				t.Fatalf("body = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHTMXExtension(t *testing.T) {
	path := HTMXExtensionPath("sse")
	if !regexp.MustCompile(`^/_assets/hx-sse-4\.0\.2\.[0-9a-f]{12}\.min\.js$`).MatchString(path) {
		t.Fatalf("HTMXExtensionPath = %q", path)
	}
	r, _ := newTestRouter(t)
	r.HTMXExtension("sse")
	r.HTMXExtension("sse") // twice is once
	r.Page("/", Head(), Public())
	rec := do(r, "GET", path, "")
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), htmx.SSE) || rec.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("GET = %d %v", rec.Code, rec.Header())
	}
	page := do(r, "GET", "/", "").Body.String()
	h, e := strings.Index(page, HTMXPath()), strings.Index(page, `<script src="`+path+`" defer></script>`)
	if h < 0 || e < h || strings.Count(page, path) != 1 {
		t.Errorf("page:\n%s", page)
	}

	plain, _ := newTestRouter(t)
	plain.Page("/", Head(), Public())
	if do(plain, "GET", path, "").Code == 200 || strings.Contains(do(plain, "GET", "/", "").Body.String(), "hx-sse") {
		t.Error("the extension is served without HTMXExtension")
	}
	defer func() {
		if recover() == nil {
			t.Error("HTMXExtension(nope) did not panic")
		}
	}()
	plain.HTMXExtension("nope")
}
