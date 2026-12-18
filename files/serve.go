package files

import (
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/mimetype"
)

// servePublic serves GET {public-path}/{key...} from the public zone.
func (s *Store) servePublic(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	rc, info, err := s.Open(r.Context(), Public, key)
	if err != nil {
		if !errors.Is(err, ErrNotFound) {
			s.log.LogAttrs(r.Context(), slog.LevelError, "files: open", slog.String("key", key), slog.Any("error", err))
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		http.NotFound(w, r)
		return
	}
	defer rc.Close()
	serveFile(w, r, rc, info, key, path.Base(key), true, "public, max-age=31536000, immutable", s.timeout)
}

// inlineType reports the types a browser may show in a page or a tab
// rather than download.
func inlineType(typ string) bool {
	return strings.HasPrefix(typ, "image/") || strings.HasPrefix(typ, "audio/") ||
		strings.HasPrefix(typ, "video/") || typ == "application/pdf"
}

// serveFile sends a stored file with headers that keep a browser from
// running it: its type from the key's extension, nosniff, a sandboxing
// CSP (without sandbox for PDF, which breaks PDF viewers), and inline
// only for images, audio, video and PDF.
//
// An htmx request (a boosted link to the file) gets an HX-Redirect to the
// same URL instead: htmx would swap the file's text into the page and run
// any htmx attributes in it, which its own CSP does not stop. The browser
// then loads the file itself, under the headers below. Sending the file
// may take timeout, in place of server.write-timeout.
func serveFile(w http.ResponseWriter, r *http.Request, rc io.ReadSeeker, info Info, key, name string, inline bool, cache string, timeout time.Duration) {
	w.Header().Add("Vary", "HX-Request")
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("HX-Redirect", r.URL.RequestURI())
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return
	}
	typ := mimetype.TypeOf(path.Ext(key))
	if typ == "" {
		typ = "application/octet-stream"
	}
	h := w.Header()
	ct := typ
	if strings.HasPrefix(typ, "text/") || typ == "application/json" {
		ct += "; charset=utf-8"
	}
	h.Set("Content-Type", ct)
	h.Set("Cache-Control", cache)
	h.Set("X-Content-Type-Options", "nosniff")
	if typ == "application/pdf" {
		h.Set("Content-Security-Policy", "default-src 'none'")
	} else {
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}
	disp := "attachment"
	if inline && inlineType(typ) {
		disp = "inline"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": name}))
	http.ServeContent(w, r, "", info.ModTime, rc)
}
