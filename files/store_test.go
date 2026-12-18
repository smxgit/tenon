package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/smxgit/tenon/web"
)

var (
	pngData = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR the rest")
	pdfData = []byte("%PDF-1.7\n the rest")
	zipData = []byte("PK\x03\x04\x14\x00\x06\x00 the rest")
)

func newTestStore(t *testing.T, c Config) (*Store, string) {
	t.Helper()
	l, dir := newTestLocal(t)
	if c.PublicPath == "" {
		c.PublicPath = "/files"
	}
	return newStore(l, c, slog.New(slog.DiscardHandler)), dir
}

func upload(name, typ string, data []byte) web.Upload {
	return web.NewUpload(name, int64(len(data)), typ, func() (io.ReadSeekCloser, error) {
		return nopCloser{bytes.NewReader(data)}, nil
	})
}

type nopCloser struct{ io.ReadSeeker }

func (nopCloser) Close() error { return nil }

func TestSaveDetects(t *testing.T) {
	s, _ := newTestStore(t, Config{})
	f, err := s.Save(t.Context(), upload("me.png", "image/png", pngData), Public)
	if err != nil {
		t.Fatal(err)
	}
	if f.Zone != Public || f.Type != "image/png" || f.Size != int64(len(pngData)) || f.Name != "me.png" || !strings.HasSuffix(f.Key, ".png") {
		t.Fatalf("File = %+v", f)
	}
	rc, _, err := s.Open(t.Context(), Public, f.Key)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if got, _ := io.ReadAll(rc); !bytes.Equal(got, pngData) {
		t.Errorf("content = %q", got)
	}
}

func TestSaveRechecks(t *testing.T) {
	s, dir := newTestStore(t, Config{})
	if _, err := s.Save(t.Context(), upload("a.png", "image/png", []byte("<html><script>x</script>")), Public); !errors.Is(err, ErrType) {
		t.Errorf("HTML claimed as PNG: %v", err)
	}
	if left := zoneFiles(t, dir, Public); len(left) != 0 {
		t.Errorf("stored: %v", left)
	}
	f, err := s.Save(t.Context(), upload("list.csv", "text/csv", []byte("a,b\n1,2\n")), Private)
	if err != nil || f.Type != "text/csv" || !strings.HasSuffix(f.Key, ".csv") {
		t.Errorf("CSV = %+v, %v", f, err)
	}
	if _, err := s.Save(t.Context(), web.Upload{}, Public); err == nil {
		t.Error("Save of no file succeeded")
	}
}

func TestWrite(t *testing.T) {
	s, _ := newTestStore(t, Config{})
	f, err := s.Write(t.Context(), Private, "export.csv", "text/csv", strings.NewReader("a,b\n"))
	if err != nil || f.Size != 4 || f.Name != "export.csv" || !strings.HasSuffix(f.Key, ".csv") || f.Zone != Private {
		t.Fatalf("Write = %+v, %v", f, err)
	}
	for _, typ := range []string{"text/html", "nope/x", "image/svg+xml"} {
		if _, err := s.Write(t.Context(), Private, "x", typ, strings.NewReader("x")); !errors.Is(err, ErrType) {
			t.Errorf("Write %s: %v", typ, err)
		}
	}
	if _, err := s.Write(t.Context(), Zone(9), "x", "text/plain", strings.NewReader("x")); err == nil {
		t.Error("Write to an unknown zone succeeded")
	}
}

func TestSaveCancelled(t *testing.T) {
	s, dir := newTestStore(t, Config{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Save(ctx, upload("me.png", "image/png", pngData), Public); err == nil {
		t.Error("Save with a cancelled context succeeded")
	}
	if left := zoneFiles(t, dir, Public); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
}

func TestURL(t *testing.T) {
	s, _ := newTestStore(t, Config{})
	key := "ab/abcdefghijklmnopqrstuvwxyz.png"
	if got := s.URL(key); got != "/files/"+key {
		t.Errorf("URL = %q", got)
	}
	s, _ = newTestStore(t, Config{PublicURL: "https://cdn.example.com/u/"})
	if got := s.URL(key); got != "https://cdn.example.com/u/"+key {
		t.Errorf("URL with public-url = %q", got)
	}
}
