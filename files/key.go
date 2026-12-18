package files

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"strings"

	"github.com/smxgit/tenon/internal/mimetype"
)

// Zone is where a file lives: Public, served by Tenon to anyone, or
// Private, sent only by the application's handlers.
type Zone int

// The zones.
const (
	Public Zone = iota + 1
	Private
)

// String returns "public" or "private", the zone's directory.
func (z Zone) String() string {
	switch z {
	case Public:
		return "public"
	case Private:
		return "private"
	}
	return fmt.Sprintf("Zone(%d)", int(z))
}

// ErrType reports a type of file that the store does not keep: one a
// browser would run, such as HTML or SVG, or one Tenon has no extension
// for.
var ErrType = errors.New("files: this type of file is not stored")

var encoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// newKey returns a new key for a file of type typ: <shard>/<id>.<ext>,
// where id is 128 random bits in lowercase base32 (26 characters) and the
// shard its first two characters.
func newKey(typ string) (string, error) {
	ext := mimetype.Extension(typ)
	if ext == "" {
		return "", ErrType
	}
	b := make([]byte, 16)
	rand.Read(b)
	id := encoding.EncodeToString(b)
	return id[:2] + "/" + id + ext, nil
}

// validKey reports whether key has exactly the form newKey gives. Every
// key from a request is checked before it reaches the disk.
func validKey(key string) bool {
	if len(key) < 3+26+2 || key[2] != '/' {
		return false
	}
	id, ext, ok := strings.Cut(key[3:], ".")
	if !ok || len(id) != 26 || id[:2] != key[:2] || len(ext) < 1 || len(ext) > 5 {
		return false
	}
	for i := range len(id) {
		if c := id[i]; !(c >= 'a' && c <= 'z' || c >= '2' && c <= '7') {
			return false
		}
	}
	for i := range len(ext) {
		if c := ext[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}
