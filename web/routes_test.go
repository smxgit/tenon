package web

import (
	"context"
	"html/template"
	"io"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// component mimics a templ.Component: same method set as View, other type.
type component interface {
	Render(ctx context.Context, w io.Writer) error
}

func templLayout(content component) component {
	return ViewFunc(func(ctx context.Context, w io.Writer) error {
		io.WriteString(w, "<html><head>")
		if err := Head().Render(ctx, w); err != nil {
			return err
		}
		io.WriteString(w, "</head><body>")
		if err := content.Render(ctx, w); err != nil {
			return err
		}
		_, err := io.WriteString(w, "</body></html>")
		return err
	})
}

type note struct {
	Title string `json:"title"`
}

func TestRouterAPI(t *testing.T) {
	r, _ := newTestRouter(t)
	r.Access(Public())
	r.SetLayout(LayoutOf(templLayout))
	r.Static("/static", fstest.MapFS{
		"app.css":      {Data: []byte("body{}")},
		"favicon.svg":  {Data: []byte("<svg/>")},
		"img/logo.png": {Data: []byte("png")},
	})
	r.Page("/", text("home"))
	r.GET("/api/notes", func(context.Context, NoInput) ([]note, error) { return []note{{"a"}}, nil })
	r.GET("/logo", func(ctx context.Context, _ NoInput) (View, error) { return text(Asset(ctx, "img/logo.png")), nil })
	admin := r.Group("/admin", Require(denyAll{}))
	admin.GET("/stats", func(context.Context, NoInput) (int, error) { return 1, nil })

	rec := do(r, "GET", "/", "")
	body := rec.Body.String()
	for _, re := range []string{
		`<script src="/_assets/htmx-[^"]+" defer></script>`,
		`<link rel="stylesheet" href="/static/app\.[0-9a-f]{12}\.css">`,
		`<link rel="icon" href="/static/favicon\.[0-9a-f]{12}\.svg" type="image/svg\+xml">`,
		`<body>home</body>`,
	} {
		if !regexp.MustCompile(re).MatchString(body) {
			t.Errorf("page lacks %s:\n%s", re, body)
		}
	}
	if rec := do(r, "GET", "/", "", "HX-Request", "true"); rec.Body.String() != "home" {
		t.Errorf("htmx fragment = %q", rec.Body.String())
	}
	if rec := do(r, "GET", "/api/notes", ""); rec.Body.String() != `[{"title":"a"}]`+"\n" ||
		rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("JSON route = %q %v", rec.Body.String(), rec.Header())
	}
	if rec := do(r, "GET", "/logo", "", "HX-Request", "true"); !regexp.MustCompile(`^/static/img/logo\.[0-9a-f]{12}\.png$`).MatchString(rec.Body.String()) {
		t.Errorf("Asset = %q", rec.Body.String())
	}
	if rec := do(r, "GET", "/admin/stats", ""); rec.Code != 403 {
		t.Errorf("group rule: %d", rec.Code)
	}
	// Unmatched paths take the format of their neighbours.
	if rec := do(r, "GET", "/api/nope", ""); !strings.Contains(rec.Header().Get("Content-Type"), "problem+json") {
		t.Errorf("API 404: %v", rec.Header())
	}
	if rec := do(r, "GET", "/nope", ""); !strings.Contains(rec.Body.String(), "<link rel=\"icon\"") || rec.Code != 404 {
		t.Errorf("page 404 not in layout: %d %q", rec.Code, rec.Body.String())
	}
	if rec := do(r, "GET", "/favicon.ico", ""); rec.Code != 204 {
		t.Errorf("/favicon.ico = %d", rec.Code)
	}
}

func TestDefaultFavicon(t *testing.T) {
	r, _ := newTestRouter(t)
	r.Access(Public())
	r.Page("/", Head())
	body := do(r, "GET", "/", "", "HX-Request", "true").Body.String()
	m := regexp.MustCompile(`<link rel="icon" href="(/_assets/tenon-favicon\.[0-9a-f]{12}\.svg)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no default favicon in %q", body)
	}
	if rec := do(r, "GET", m[1], ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "<svg") {
		t.Fatalf("favicon: %d", rec.Code)
	}
}

func TestConfiguredFavicon(t *testing.T) {
	r := NewRouter(RouterOptions{Favicon: "icons/brand.png"})
	r.Access(Public())
	r.Static("/static", fstest.MapFS{"icons/brand.png": {Data: []byte("png")}, "favicon.svg": {Data: []byte("<svg/>")}})
	r.Page("/", Head())
	body := do(r, "GET", "/", "", "HX-Request", "true").Body.String()
	if !regexp.MustCompile(`href="/static/icons/brand\.[0-9a-f]{12}\.png" type="image/png"`).MatchString(body) {
		t.Fatalf("configured favicon not used: %q", body)
	}
}

func TestDefaultDenyWithoutAccess(t *testing.T) {
	r, _ := newTestRouter(t)
	defer func() {
		if p := recover(); p == nil || !strings.Contains(p.(string), "declares no access rule") {
			t.Fatalf("panic = %v", p)
		}
	}()
	r.Page("/", text("x"))
}

func TestAccessAfterRoutes(t *testing.T) {
	r, _ := newTestRouter(t)
	r.Page("/", text("x"), Public())
	defer func() {
		if p := recover(); p == nil || !strings.Contains(p.(string), "before declaring routes") {
			t.Fatalf("panic = %v", p)
		}
	}()
	r.Access(Public())
}

func TestTemplateLayout(t *testing.T) {
	tmpl := template.Must(template.New("").Parse(
		`{{define "layout"}}<html><head>{{.Head}}</head><body>{{.Content}}</body></html>{{end}}` +
			`{{define "home"}}<h1>{{.}}</h1>{{end}}`))
	r, _ := newTestRouter(t)
	r.Access(Public())
	r.SetLayout(TemplateLayout(tmpl, "layout"))
	r.Page("/", Template(tmpl, "home", "<hi>"))
	body := do(r, "GET", "/", "").Body.String()
	if !strings.Contains(body, "<body><h1>&lt;hi&gt;</h1></body>") || !strings.Contains(body, `<script src="/_assets/htmx-`) {
		t.Fatalf("body = %q", body)
	}
}
