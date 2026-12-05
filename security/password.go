package security

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Hasher hashes passwords into PHC strings ($scheme$params$salt$hash) and
// verifies them. The starters/argon2 module provides argon2id; this package
// provides [PBKDF2]. A type satisfies Hasher by its methods alone, so a
// starter needs no import of Tenon.
type Hasher interface {
	// Scheme is the PHC identifier, such as "pbkdf2-sha256".
	Scheme() string
	// Hash returns the encoded hash of password, with a fresh salt.
	Hash(password string) (string, error)
	// Verify reports whether password matches encoded, and whether encoded
	// should be replaced by a new Hash because its parameters are weaker
	// than the current ones. err is for malformed encodings only.
	Verify(password, encoded string) (ok, rehash bool, err error)
}

// MaxPasswordBytes bounds the passwords Hash and Verify accept.
const MaxPasswordBytes = 4096

// ErrPasswordLength is returned for an empty or too long password.
var ErrPasswordLength = errors.New("security: password is empty or longer than 4096 bytes")

// ErrUnknownScheme is returned for an encoding no hasher handles.
var ErrUnknownScheme = errors.New("security: unknown password hash scheme")

// PBKDF2 hashes with PBKDF2-HMAC-SHA256, the default when the argon2
// starter is not used.
type PBKDF2 struct {
	// Iterations is the work factor; 0 means DefaultPBKDF2Iterations.
	Iterations int
}

// DefaultPBKDF2Iterations follows the OWASP recommendation for
// PBKDF2-HMAC-SHA256.
const DefaultPBKDF2Iterations = 600_000

const (
	pbkdf2Scheme = "pbkdf2-sha256"
	saltBytes    = 16
	keyBytes     = 32
)

var b64 = base64.RawStdEncoding

func (p PBKDF2) iterations() int {
	if p.Iterations <= 0 {
		return DefaultPBKDF2Iterations
	}
	return p.Iterations
}

// Scheme returns "pbkdf2-sha256".
func (PBKDF2) Scheme() string { return pbkdf2Scheme }

// Hash returns $pbkdf2-sha256$i=<iterations>,l=32$<salt>$<hash>.
func (p PBKDF2) Hash(password string) (string, error) {
	if len(password) == 0 || len(password) > MaxPasswordBytes {
		return "", ErrPasswordLength
	}
	salt := make([]byte, saltBytes)
	rand.Read(salt)
	n := p.iterations()
	key, err := pbkdf2.Key(sha256.New, password, salt, n, keyBytes)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("$%s$i=%d,l=%d$%s$%s", pbkdf2Scheme, n, keyBytes, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// Verify checks password against a pbkdf2-sha256 PHC string. rehash is true
// when it used fewer iterations than p.
func (p PBKDF2) Verify(password, encoded string) (bool, bool, error) {
	if SchemeOf(encoded) != pbkdf2Scheme {
		return false, false, ErrUnknownScheme
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 5 {
		return false, false, errors.New("security: malformed password hash")
	}
	n, l := 0, keyBytes
	seen := map[string]bool{}
	for kv := range strings.SplitSeq(parts[2], ",") {
		k, v, _ := strings.Cut(kv, "=")
		if seen[k] {
			return false, false, errors.New("security: malformed pbkdf2 parameters")
		}
		seen[k] = true
		x, err := strconv.Atoi(v)
		if err != nil || x <= 0 {
			return false, false, errors.New("security: malformed pbkdf2 parameters")
		}
		switch k {
		case "i":
			n = x
		case "l":
			l = x
		default:
			return false, false, errors.New("security: malformed pbkdf2 parameters")
		}
	}
	// Bound the work an attacker who can write hashes could cause.
	if n == 0 || n > 100_000_000 || l < 16 || l > 64 {
		return false, false, errors.New("security: pbkdf2 parameters out of range")
	}
	salt, err1 := b64.DecodeString(parts[3])
	want, err2 := b64.DecodeString(parts[4])
	if err1 != nil || err2 != nil || len(salt) < 8 || len(want) != l {
		return false, false, errors.New("security: malformed pbkdf2 salt or hash")
	}
	if len(password) == 0 || len(password) > MaxPasswordBytes {
		return false, false, nil
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, n, l)
	if err != nil {
		return false, false, err
	}
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, false, nil
	}
	return true, n < p.iterations() || l < keyBytes, nil
}

// Hashers combines hashers: new hashes use primary; Verify picks the hasher
// by the scheme of the encoding, and asks for a rehash when it is not the
// primary's. Use it to move users to a new scheme at their next login.
func Hashers(primary Hasher, older ...Hasher) Hasher {
	return multiHasher{primary: primary, all: append([]Hasher{primary}, older...)}
}

type multiHasher struct {
	primary Hasher
	all     []Hasher
}

func (m multiHasher) Scheme() string                       { return m.primary.Scheme() }
func (m multiHasher) Hash(password string) (string, error) { return m.primary.Hash(password) }

func (m multiHasher) Verify(password, encoded string) (bool, bool, error) {
	scheme := SchemeOf(encoded)
	for i, h := range m.all {
		if h.Scheme() != scheme {
			continue
		}
		ok, rehash, err := h.Verify(password, encoded)
		return ok, ok && (rehash || i > 0), err
	}
	return false, false, ErrUnknownScheme
}

// SchemeOf returns the scheme of a PHC string, or "".
func SchemeOf(encoded string) string {
	rest, ok := strings.CutPrefix(encoded, "$")
	if !ok {
		return ""
	}
	scheme, _, _ := strings.Cut(rest, "$")
	return scheme
}
