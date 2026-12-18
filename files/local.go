package files

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"time"
)

// ErrNotFound reports a key that names no file, or a malformed key.
var ErrNotFound = errors.New("files: no such file")

// Info describes a stored file.
type Info struct {
	Size    int64
	ModTime time.Time
}

// Backend moves the bytes of files. The local disk is the default; a
// starter may provide another, such as S3. A Backend sees only keys that
// Store made or checked.
type Backend interface {
	// Put writes the content of r under key, atomically: a failed or
	// cancelled Put leaves nothing. It returns the size written.
	Put(ctx context.Context, zone Zone, key string, r io.Reader) (int64, error)
	// Open returns the content of key, or ErrNotFound.
	Open(ctx context.Context, zone Zone, key string) (io.ReadSeekCloser, Info, error)
	// Delete removes key; a missing key is not an error.
	Delete(ctx context.Context, zone Zone, key string) error
}

// local is the Backend on the local disk: one os.Root for each zone, so
// that no key, link or bug reaches outside it.
type local struct {
	roots map[Zone]*os.Root
}

// newLocal opens the zones under dir, creating them, and checks that it
// can write in each.
func newLocal(dir string) (*local, error) {
	l := &local{roots: map[Zone]*os.Root{}}
	for _, z := range []Zone{Public, Private} {
		zdir := filepath.Join(dir, z.String())
		if err := os.MkdirAll(zdir, 0o750); err != nil {
			l.Close()
			return nil, fmt.Errorf("files: %s: %w", zdir, err)
		}
		root, err := os.OpenRoot(zdir)
		if err != nil {
			l.Close()
			return nil, fmt.Errorf("files: %s: %w", zdir, err)
		}
		l.roots[z] = root
		probe := ".probe-" + random()
		if err := root.WriteFile(probe, nil, 0o640); err != nil {
			l.Close()
			return nil, fmt.Errorf("files: %s is not writable: %w", zdir, err)
		}
		root.Remove(probe)
	}
	return l, nil
}

// Close closes the roots.
func (l *local) Close() error {
	for _, r := range l.roots {
		r.Close()
	}
	return nil
}

func (l *local) root(z Zone, key string) (*os.Root, error) {
	r, ok := l.roots[z]
	if !ok || !validKey(key) {
		return nil, ErrNotFound
	}
	return r, nil
}

// Put implements Backend: a temporary file in the shard, synced, then
// renamed to the key.
func (l *local) Put(ctx context.Context, z Zone, key string, r io.Reader) (n int64, err error) {
	root, err := l.root(z, key)
	if err != nil {
		return 0, fmt.Errorf("files: bad key %q", key)
	}
	shard := path.Dir(key)
	if err := root.MkdirAll(shard, 0o750); err != nil {
		return 0, err
	}
	tmp := shard + "/.tmp-" + random()
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			f.Close()
			root.Remove(tmp)
		}
	}()
	n, err = io.CopyBuffer(f, ctxReader{ctx, r}, make([]byte, 32<<10))
	if err != nil {
		return n, err
	}
	if err = f.Sync(); err != nil {
		return n, err
	}
	if err = f.Close(); err != nil {
		return n, err
	}
	if err = root.Rename(tmp, key); err != nil {
		return n, err
	}
	return n, nil
}

// Open implements Backend.
func (l *local) Open(_ context.Context, z Zone, key string) (io.ReadSeekCloser, Info, error) {
	root, err := l.root(z, key)
	if err != nil {
		return nil, Info{}, err
	}
	f, err := root.Open(key)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, Info{}, ErrNotFound
	}
	if err != nil {
		return nil, Info{}, err
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		if err == nil {
			err = ErrNotFound
		}
		return nil, Info{}, err
	}
	return f, Info{Size: st.Size(), ModTime: st.ModTime()}, nil
}

// Delete implements Backend.
func (l *local) Delete(_ context.Context, z Zone, key string) error {
	root, err := l.root(z, key)
	if err != nil {
		return err
	}
	if err := root.Remove(key); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// ctxReader stops a copy when its context ends.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

func random() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}
