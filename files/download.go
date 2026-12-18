package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"time"

	"github.com/smxgit/tenon/web"
)

// DownloadOption configures a download.
type DownloadOption func(*download)

// As sets the file name the browser saves the download under; it is
// cleaned like web.Upload.Name. By default, the key's base name.
func As(name string) DownloadOption { return func(d *download) { d.name = web.CleanName(name) } }

// Inline shows an image, audio, video or PDF in the browser instead of
// downloading it; other types are still downloaded.
func Inline() DownloadOption { return func(d *download) { d.inline = true } }

// Download returns a view that sends the file key of zone z, for a page
// handler that has checked who asks:
//
//	return store.Download(ctx, files.Private, doc.Key, files.As(doc.Name))
//
// A missing file is a 404 error. The view is an http.Handler: a plain
// handler may call its ServeHTTP. Private files are never cached.
func (s *Store) Download(ctx context.Context, z Zone, key string, opts ...DownloadOption) (web.View, error) {
	rc, info, err := s.Open(ctx, z, key)
	if errors.Is(err, ErrNotFound) {
		return nil, web.NotFound("no such file")
	}
	if err != nil {
		return nil, err
	}
	d := &download{rc: rc, info: info, key: key, name: path.Base(key), cache: "private, no-store", timeout: s.timeout}
	if z == Public {
		d.cache = "public, max-age=31536000, immutable"
	}
	for _, o := range opts {
		o(d)
	}
	return d, nil
}

// download is a file to send, open until ServeHTTP.
type download struct {
	rc        io.ReadSeekCloser
	info      Info
	key, name string
	inline    bool
	cache     string
	timeout   time.Duration
}

// Render implements web.View; a download is served, not rendered.
func (d *download) Render(context.Context, io.Writer) error {
	d.rc.Close()
	return fmt.Errorf("files: the download of %s is served by its ServeHTTP, not rendered", d.key)
}

// ServeHTTP sends the file, then closes it.
func (d *download) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer d.rc.Close()
	serveFile(w, r, d.rc, d.info, d.key, d.name, d.inline, d.cache, d.timeout)
}
