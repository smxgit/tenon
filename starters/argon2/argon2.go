// Package argon2 is the Tenon starter for argon2id password hashing. It
// lives in its own module so that Tenon's root module keeps no dependency.
//
//	hasher := security.Hashers(argon2.New(), security.PBKDF2{})
//
// Argon2 satisfies security.Hasher by its methods; this package does not
// import Tenon.
package argon2

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Argon2 hashes with argon2id into PHC strings:
// $argon2id$v=19$m=<KiB>,t=<passes>,p=<lanes>$<salt>$<hash>.
type Argon2 struct {
	Memory  uint32 // KiB
	Time    uint32 // passes
	Threads uint8
}

// New returns the OWASP recommended parameters: 19 MiB, 2 passes, 1 lane.
func New() Argon2 { return Argon2{Memory: 19 * 1024, Time: 2, Threads: 1} }

const (
	scheme   = "argon2id"
	saltLen  = 16
	keyLen   = 32
	maxBytes = 4096
)

var b64 = base64.RawStdEncoding

// Scheme returns "argon2id".
func (Argon2) Scheme() string { return scheme }

// Hash returns the PHC encoding of password with a fresh salt.
func (a Argon2) Hash(password string) (string, error) {
	if len(password) == 0 || len(password) > maxBytes {
		return "", errors.New("argon2: password is empty or longer than 4096 bytes")
	}
	if a.Memory < 8*uint32(a.Threads) || a.Time == 0 || a.Threads == 0 {
		return "", errors.New("argon2: invalid parameters")
	}
	salt := make([]byte, saltLen)
	rand.Read(salt)
	key := argon2.IDKey([]byte(password), salt, a.Time, a.Memory, a.Threads, keyLen)
	return fmt.Sprintf("$%s$v=%d$m=%d,t=%d,p=%d$%s$%s", scheme, argon2.Version, a.Memory, a.Time, a.Threads,
		b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// Verify checks password against an argon2id PHC string; rehash is true
// when the encoding used less memory or fewer passes than a.
func (a Argon2) Verify(password, encoded string) (ok, rehash bool, err error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != scheme {
		return false, false, errors.New("argon2: not an argon2id hash")
	}
	if parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return false, false, errors.New("argon2: unsupported version")
	}
	var m, t, p uint64
	seen := 0
	for kv := range strings.SplitSeq(parts[3], ",") {
		k, v, _ := strings.Cut(kv, "=")
		x, err := strconv.ParseUint(v, 10, 32)
		if err != nil || x == 0 {
			return false, false, errors.New("argon2: malformed parameters")
		}
		switch k {
		case "m":
			m = x
		case "t":
			t = x
		case "p":
			p = x
		default:
			return false, false, errors.New("argon2: malformed parameters")
		}
		seen++
	}
	// Bound the work an attacker who can write hashes could cause.
	if seen != 3 || m == 0 || t == 0 || p == 0 || p > 255 || m > 4*1024*1024 || t > 100 || m < 8*p {
		return false, false, errors.New("argon2: parameters out of range")
	}
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(salt) < 8 || len(want) < 16 || len(want) > 64 {
		return false, false, errors.New("argon2: malformed salt or hash")
	}
	if len(password) == 0 || len(password) > maxBytes {
		return false, false, nil
	}
	got := argon2.IDKey([]byte(password), salt, uint32(t), uint32(m), uint8(p), uint32(len(want)))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, false, nil
	}
	return true, uint32(m) < a.Memory || uint32(t) < a.Time || len(want) < keyLen, nil
}
