package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/mimetype"
	"github.com/smxgit/tenon/web"
)

// File is a stored file. The application keeps Key, and Name if it shows
// it, in its own tables.
type File struct {
	// Key names the file in its zone; the server chose it.
	Key string
	// Zone is where the file lives.
	Zone Zone
	// Name is the client's file name, cleaned, or the name given to Write.
	Name string
	// Size is the size in bytes.
	Size int64
	// Type is the media type, detected from the content for Save.
	Type string
}

// Store keeps files in the public and private zones of its Backend. The
// module provides it: a.Need[*files.Store]().
type Store struct {
	b                     Backend
	publicPath, publicURL string
	log                   *slog.Logger
	timeout               time.Duration
}

func newStore(b Backend, c Config, log *slog.Logger) *Store {
	s := &Store{b: b, publicPath: strings.TrimSuffix(c.PublicPath, "/"), log: log, timeout: c.DownloadTimeout}
	if s.timeout <= 0 {
		s.timeout = 30 * time.Minute
	}
	if c.PublicURL != "" {
		s.publicURL = strings.TrimSuffix(c.PublicURL, "/")
	}
	return s
}

// stored reports whether files of type typ are kept: not a type a browser
// runs, and one Tenon has an extension for.
func stored(typ string) bool {
	return !mimetype.Refused(typ) && mimetype.Extension(typ) != ""
}

func checkZone(z Zone) error {
	if z != Public && z != Private {
		return fmt.Errorf("files: unknown zone %v", z)
	}
	return nil
}

// Save stores the uploaded file u in zone z. Its type is detected again
// from the content: an Upload built by hand is not trusted. It returns
// ErrType for a type the store does not keep.
func (s *Store) Save(ctx context.Context, u web.Upload, z Zone) (File, error) {
	if err := checkZone(z); err != nil {
		return File{}, err
	}
	rc, err := u.Open()
	if err != nil {
		return File{}, err
	}
	defer rc.Close()
	head := make([]byte, 512)
	n, err := io.ReadFull(rc, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return File{}, err
	}
	typ := mimetype.Detect(head[:n], u.Type, u.Name)
	if !stored(typ) {
		return File{}, ErrType
	}
	if _, err := rc.Seek(0, io.SeekStart); err != nil {
		return File{}, err
	}
	return s.put(ctx, z, u.Name, typ, rc)
}

// Write stores the content of r, a file the application made, in zone z
// with the type typ and the display name name. It returns ErrType for a
// type the store does not keep.
func (s *Store) Write(ctx context.Context, z Zone, name, typ string, r io.Reader) (File, error) {
	if err := checkZone(z); err != nil {
		return File{}, err
	}
	if !stored(typ) {
		return File{}, ErrType
	}
	return s.put(ctx, z, web.CleanName(name), typ, r)
}

func (s *Store) put(ctx context.Context, z Zone, name, typ string, r io.Reader) (File, error) {
	key, err := newKey(typ)
	if err != nil {
		return File{}, err
	}
	n, err := s.b.Put(ctx, z, key, r)
	if err != nil {
		return File{}, fmt.Errorf("files: store %s: %w", name, err)
	}
	return File{Key: key, Zone: z, Name: name, Size: n, Type: typ}, nil
}

// Open returns the content of the file key of zone z, or ErrNotFound. The
// caller closes it.
func (s *Store) Open(ctx context.Context, z Zone, key string) (io.ReadSeekCloser, Info, error) {
	if !validKey(key) || checkZone(z) != nil {
		return nil, Info{}, ErrNotFound
	}
	return s.b.Open(ctx, z, key)
}

// Delete removes the file key of zone z. A missing file is not an error.
func (s *Store) Delete(ctx context.Context, z Zone, key string) error {
	if !validKey(key) || checkZone(z) != nil {
		return ErrNotFound
	}
	return s.b.Delete(ctx, z, key)
}

// URL returns the URL of the public file key: under files.public-url when
// set (a CDN), else under files.public-path.
func (s *Store) URL(key string) string {
	if s.publicURL != "" {
		return s.publicURL + "/" + key
	}
	return s.publicPath + "/" + key
}
