package acme

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
)

// Store keeps account keys and certificates. Names are slash-separated
// relative paths. Several instances that serve the same domains should
// share a Store.
type Store interface {
	// Get returns the data saved under name, or an error wrapping
	// fs.ErrNotExist.
	Get(ctx context.Context, name string) ([]byte, error)
	// Put saves data under name, replacing it atomically.
	Put(ctx context.Context, name string, data []byte) error
}

// DirStore is a Store in a local directory, readable by the owner only.
// It holds private keys: keep it out of backups that others can read, or
// on an encrypted disk.
type DirStore struct{ root *os.Root }

// NewDirStore opens dir, creating it if needed. Paths cannot leave it,
// even through symbolic links.
func NewDirStore(dir string) (*DirStore, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("acme: store: %w", err)
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("acme: store: %w", err)
	}
	return &DirStore{root: r}, nil
}

func checkName(name string) error {
	if name == "" || !fs.ValidPath(name) || strings.Contains(name, "\\") {
		return fmt.Errorf("acme: invalid store name %q", name)
	}
	return nil
}

// Get reads name.
func (s *DirStore) Get(_ context.Context, name string) ([]byte, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	return s.root.ReadFile(name)
}

// Put writes name through a temporary file and a rename.
func (s *DirStore) Put(_ context.Context, name string, data []byte) error {
	if err := checkName(name); err != nil {
		return err
	}
	if dir := path.Dir(name); dir != "." {
		if err := s.root.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	var r [8]byte
	rand.Read(r[:])
	tmp := name + ".tmp-" + hex.EncodeToString(r[:])
	if err := s.root.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := s.root.Rename(tmp, name); err != nil {
		_ = s.root.Remove(tmp)
		return err
	}
	return nil
}

// Close releases the directory.
func (s *DirStore) Close() error { return s.root.Close() }

// isNotFound reports a missing entry.
func isNotFound(err error) bool { return errors.Is(err, fs.ErrNotExist) }
