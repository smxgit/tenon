package files_test

import (
	"context"
	"mime"
	"net/http"
	"strings"
	"testing"

	"github.com/smxgit/tenon/files"
	"github.com/smxgit/tenon/web"
)

// DocInput is the key of GET /doc/{key...}.
type DocInput struct{ Key string }

func (in *DocInput) Bind(r *http.Request) error { in.Key = r.PathValue("key"); return nil }

func TestDownload(t *testing.T) {
	s, r, err := install(t, dirYAML(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	pdf, _ := s.Write(ctx, files.Private, "x.pdf", "application/pdf", strings.NewReader("%PDF-1.7\n"))
	png, _ := s.Write(ctx, files.Private, "x.png", "image/png", strings.NewReader("\x89PNG\r\n\x1a\n"))
	zip, _ := s.Write(ctx, files.Private, "x.zip", "application/zip", strings.NewReader("PK\x03\x04"))
	var opts []files.DownloadOption
	r.GET("/doc/{key...}", func(ctx context.Context, in DocInput) (web.View, error) {
		return s.Download(ctx, files.Private, in.Key, opts...)
	}, web.Public())

	opts = []files.DownloadOption{files.As("Facture été.pdf")}
	w := get(r, "/doc/"+pdf.Key)
	if w.Code != 200 || w.Header().Get("Cache-Control") != "private, no-store" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("pdf: %d %v", w.Code, w.Header())
	}
	disp, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
	if err != nil || disp != "attachment" || params["filename"] != "Facture été.pdf" {
		t.Errorf("disposition %q: %v %v", w.Header().Get("Content-Disposition"), disp, params)
	}
	opts = []files.DownloadOption{files.Inline()}
	if d := get(r, "/doc/"+png.Key).Header().Get("Content-Disposition"); !strings.HasPrefix(d, "inline") {
		t.Errorf("inline png: %q", d)
	}
	if d := get(r, "/doc/"+zip.Key).Header().Get("Content-Disposition"); !strings.HasPrefix(d, "attachment") {
		t.Errorf("inline zip: %q", d)
	}
	opts = nil
	if w := get(r, "/doc/ab/abcdefghijklmnopqrstuvwxyz.png"); w.Code != 404 {
		t.Errorf("missing file = %d", w.Code)
	}
	if w := get(r, "/doc/../../etc/passwd"); w.Code == 200 {
		t.Errorf("bad key = %d", w.Code)
	}
}

func TestDownloadNames(t *testing.T) {
	s, r, err := install(t, dirYAML(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	f, _ := s.Write(t.Context(), files.Private, "x.pdf", "application/pdf", strings.NewReader("%PDF-1.7\n"))
	var name string
	r.GET("/doc", func(ctx context.Context, _ web.NoInput) (web.View, error) {
		return s.Download(ctx, files.Private, f.Key, files.As(name))
	}, web.Public())
	for in, want := range map[string]string{
		`a"b.pdf`:            `a"b.pdf`,
		"a;b.pdf":            "a;b.pdf",
		"a\r\nX-Evil: y.pdf": "aX-Evil: y.pdf",
		"../../etc/passwd":   "passwd",
	} {
		name = in
		h := get(r, "/doc").Header()
		d := h.Get("Content-Disposition")
		_, params, err := mime.ParseMediaType(d)
		if err != nil || params["filename"] != want || strings.ContainsAny(d, "\r\n") || h.Get("X-Evil") != "" {
			t.Errorf("As(%q): %q, %v, %v", in, d, params, err)
		}
	}
}
