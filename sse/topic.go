package sse

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const maxTopic = 128

// Topic builds a topic from any values, such as a kind and an id that is
// an e-mail or an upper-case ULID: Topic("user", u.ID). It joins the parts
// with ":", keeps lowercase letters, digits, "." and "-", and escapes any
// other byte as "_" and two hex digits; a result over 128 bytes becomes
// its first 80 bytes, "__" (which escaping never writes) and 32 hex digits
// of its SHA-256. The same parts
// always give the same topic, and different parts different topics.
func Topic(parts ...string) string {
	var b strings.Builder
	for i, p := range parts {
		if i > 0 {
			b.WriteByte(':')
		}
		for j := range len(p) {
			c := p[j]
			if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-' {
				b.WriteByte(c)
				continue
			}
			b.WriteByte('_')
			b.WriteString(hex.EncodeToString([]byte{c}))
		}
	}
	t := b.String()
	if t == "" {
		t = "_"
	}
	if len(t) > maxTopic {
		sum := sha256.Sum256([]byte(t))
		t = t[:80] + "__" + hex.EncodeToString(sum[:16])
	}
	return t
}

// validTopic reports whether t is a topic: [a-z0-9:_.-], 1 to 128 bytes.
func validTopic(t string) bool {
	if len(t) == 0 || len(t) > maxTopic {
		return false
	}
	for i := range len(t) {
		c := t[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == ':' || c == '_' || c == '.' || c == '-') {
			return false
		}
	}
	return true
}
