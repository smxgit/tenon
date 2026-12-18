package files

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func newTestLocal(t *testing.T) (*local, string) {
	t.Helper()
	dir := t.TempDir()
	l, err := newLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l, dir
}

// zoneFiles lists the regular files of a zone.
func zoneFiles(t *testing.T, dir string, z Zone) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(filepath.Join(dir, z.String()), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestLocalRoundTrip(t *testing.T) {
	l, dir := newTestLocal(t)
	ctx := t.Context()
	key, _ := newKey("image/png")
	n, err := l.Put(ctx, Public, key, strings.NewReader("hello"))
	if err != nil || n != 5 {
		t.Fatalf("Put = %d, %v", n, err)
	}
	rc, info, err := l.Open(ctx, Public, key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != "hello" || info.Size != 5 || info.ModTime.IsZero() {
		t.Fatalf("Open = %q, %+v", got, info)
	}
	if runtime.GOOS != "windows" {
		st, _ := os.Stat(filepath.Join(dir, "public", filepath.FromSlash(key)))
		sd, _ := os.Stat(filepath.Join(dir, "public", key[:2]))
		if st.Mode().Perm() != 0o640 || sd.Mode().Perm() != 0o750 {
			t.Errorf("modes %v %v", st.Mode().Perm(), sd.Mode().Perm())
		}
	}
	if err := l.Delete(ctx, Public, key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := l.Open(ctx, Public, key); !errors.Is(err, ErrNotFound) {
		t.Errorf("Open after Delete = %v", err)
	}
	if err := l.Delete(ctx, Public, key); err != nil {
		t.Errorf("Delete of a missing key = %v", err)
	}
}

func TestLocalZonesApart(t *testing.T) {
	l, _ := newTestLocal(t)
	key, _ := newKey("image/png")
	l.Put(t.Context(), Public, key, strings.NewReader("x"))
	if _, _, err := l.Open(t.Context(), Private, key); !errors.Is(err, ErrNotFound) {
		t.Errorf("Open in the other zone = %v", err)
	}
}

func TestLocalBadKey(t *testing.T) {
	l, _ := newTestLocal(t)
	if _, _, err := l.Open(t.Context(), Public, "../private/x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Open of a bad key = %v", err)
	}
	if _, err := l.Put(t.Context(), Public, "../x", strings.NewReader("x")); err == nil {
		t.Error("Put of a bad key succeeded")
	}
}

func TestLocalSymlinkOut(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges")
	}
	l, dir := newTestLocal(t)
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, []byte("secret"), 0o600)
	key, _ := newKey("image/png")
	os.MkdirAll(filepath.Join(dir, "public", key[:2]), 0o750)
	if err := os.Symlink(secret, filepath.Join(dir, "public", filepath.FromSlash(key))); err != nil {
		t.Fatal(err)
	}
	rc, _, err := l.Open(t.Context(), Public, key)
	if err == nil {
		got, _ := io.ReadAll(rc)
		rc.Close()
		t.Fatalf("served a symlink out of the zone: %q", got)
	}
}

type failingReader struct{ n int }

func (r *failingReader) Read(p []byte) (int, error) {
	if r.n >= 10 {
		return 0, errors.New("broken")
	}
	r.n += len(p)
	return len(p), nil
}

func TestLocalPutFails(t *testing.T) {
	l, dir := newTestLocal(t)
	key, _ := newKey("image/png")
	if _, err := l.Put(t.Context(), Public, key, &failingReader{}); err == nil {
		t.Error("Put of a failing reader succeeded")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := l.Put(ctx, Public, key, bytes.NewReader(make([]byte, 1<<20))); err == nil {
		t.Error("Put with a cancelled context succeeded")
	}
	if left := zoneFiles(t, dir, Public); len(left) != 0 {
		t.Errorf("files left: %v", left)
	}
}

func TestNewLocalNotADir(t *testing.T) {
	f := filepath.Join(t.TempDir(), "plain")
	os.WriteFile(f, nil, 0o600)
	_, err := newLocal(f)
	if err == nil || !strings.Contains(err.Error(), f) {
		t.Errorf("newLocal on a file = %v", err)
	}
}
