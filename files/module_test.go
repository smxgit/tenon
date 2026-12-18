package files_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/files"
	"github.com/smxgit/tenon/web"
)

const serverYAML = "server:\n  addr: 127.0.0.1:0\nmanagement:\n  addr: 127.0.0.1:0\n"

// install runs the wiring with files.Module and returns the store and the
// router.
func install(t *testing.T, yaml string) (*files.Store, *web.Router, error) {
	t.Helper()
	var s *files.Store
	var r *web.Router
	err := tenon.RunContext(context.Background(), func(a *tenon.App) error {
		a.Install(files.Module())
		s, _ = a.Lookup[*files.Store]()
		r = a.Router()
		return nil
	}, tenon.WithConfig(config.Options{
		FS:  fstest.MapFS{"application.yaml": {Data: []byte(yaml)}},
		Env: []string{"TENON_PROFILE=dev", "TENON_INSPECT=routes"}, Args: []string{}, SecretDirs: []string{},
	}), tenon.WithLogOutput(io.Discard), tenon.WithInspectOutput(io.Discard))
	return s, r, err
}

func dirYAML(dir string) string { return serverYAML + "files:\n  dir: " + dir + "\n" }

func TestModuleConfig(t *testing.T) {
	plain := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(plain, nil, 0o600)
	for _, c := range []struct{ name, yaml, want string }{
		{"relative path", dirYAML(t.TempDir()) + "  public-path: files\n", "files.public-path"},
		{"dev ui path", dirYAML(t.TempDir()) + "  public-path: /_tenon/files\n", "files.public-path"},
		{"bad url", dirYAML(t.TempDir()) + "  public-url: cdn.example.com\n", "files.public-url"},
		{"dir is a file", dirYAML(plain), plain},
	} {
		if _, _, err := install(t, c.yaml); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

func get(h http.Handler, path string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func TestPublicRoute(t *testing.T) {
	s, r, err := install(t, dirYAML(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	save := func(z files.Zone, name, typ, content string) files.File {
		f, err := s.Write(ctx, z, name, typ, strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	png := save(files.Public, "a.png", "image/png", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	w := get(r, s.URL(png.Key))
	h := w.Header()
	if w.Code != 200 || h.Get("Content-Type") != "image/png" || h.Get("Cache-Control") != "public, max-age=31536000, immutable" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" ||
		!strings.HasPrefix(h.Get("Content-Disposition"), "inline") {
		t.Errorf("png: %d %v", w.Code, h)
	}
	pdf := save(files.Public, "a.pdf", "application/pdf", "%PDF-1.7\n")
	if h := get(r, s.URL(pdf.Key)).Header(); h.Get("Content-Security-Policy") != "default-src 'none'" || !strings.HasPrefix(h.Get("Content-Disposition"), "inline") {
		t.Errorf("pdf: %v", h)
	}
	zip := save(files.Public, "a.zip", "application/zip", "PK\x03\x04")
	if h := get(r, s.URL(zip.Key)).Header(); !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") {
		t.Errorf("zip: %v", h)
	}
	txt := save(files.Public, "a.txt", "text/plain", "hello world")
	if h := get(r, s.URL(txt.Key)).Header(); h.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Errorf("text: %v", h)
	}
	if w := get(r, s.URL(txt.Key), "Range", "bytes=0-3"); w.Code != 206 || w.Body.String() != "hell" {
		t.Errorf("range: %d %q", w.Code, w.Body)
	}
	priv := save(files.Private, "p.png", "image/png", "\x89PNG\r\n\x1a\n")
	for _, p := range []string{"/files/" + priv.Key, "/files/../private/" + priv.Key, "/files/ab/x.png", "/files/" + png.Key[:2] + "/", "/files/%2e%2e/private/" + priv.Key} {
		// The mux redirects a path with .. to its clean form: never the file.
		if w := get(r, p); w.Code == 200 || w.Body.Len() > 0 && strings.Contains(w.Body.String(), "PNG") {
			t.Errorf("%s = %d %q", p, w.Code, w.Body)
		}
	}
}

// TestHTMXGetsNoFile checks that a boosted htmx request for a file gets a
// redirect, never the file's text swapped into the page, where htmx would
// run the attributes it carries.
func TestHTMXGetsNoFile(t *testing.T) {
	s, r, err := install(t, dirYAML(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := s.Write(t.Context(), files.Private, "n.txt", "text/plain", strings.NewReader(`<span hx-post="/x" hx-trigger="load">x</span>`))
	pub, _ := s.Write(t.Context(), files.Public, "n.txt", "text/plain", strings.NewReader(`<span hx-post="/x" hx-trigger="load">x</span>`))
	r.GET("/doc/{key...}", func(ctx context.Context, in DocInput) (web.View, error) {
		return s.Download(ctx, files.Private, in.Key)
	}, web.Public())
	for _, p := range []string{s.URL(pub.Key), "/doc/" + f.Key} {
		w := get(r, p, "HX-Request", "true")
		if w.Body.Len() != 0 || w.Header().Get("HX-Redirect") != p || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s with HX-Request: %d %v %q", p, w.Code, w.Header(), w.Body)
		}
		if v := get(r, p).Header().Values("Vary"); !slices.Contains(v, "HX-Request") {
			t.Errorf("%s: Vary = %v", p, v)
		}
	}
}
