package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"hash"
	"net/url"
	"strings"
	"time"
)

// TOTP generates and checks time-based one-time passwords (RFC 6238), as
// authenticator apps show them. The zero value of each field means the
// common defaults: SHA1, 6 digits, 30 seconds, one step of clock skew.
type TOTP struct {
	Secret    []byte
	Algorithm string // "SHA1", "SHA256" or "SHA512"
	Digits    int    // 6 to 8
	Period    time.Duration
	// Skew is how many steps before and after the current one are
	// accepted, for clocks that drift.
	Skew int
}

// NewTOTPSecret returns a random 160-bit secret, the size RFC 4226
// recommends.
func NewTOTPSecret() []byte {
	b := make([]byte, 20)
	rand.Read(b)
	return b
}

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

func (t TOTP) params() (func() hash.Hash, string, int, time.Duration, int) {
	alg, h := "SHA1", sha1.New
	switch strings.ToUpper(t.Algorithm) {
	case "SHA256":
		alg, h = "SHA256", sha256.New
	case "SHA512":
		alg, h = "SHA512", sha512.New
	}
	digits := t.Digits
	if digits < 6 || digits > 8 {
		digits = 6
	}
	period := t.Period
	if period <= 0 {
		period = 30 * time.Second
	}
	skew := t.Skew
	if skew <= 0 {
		skew = 1
	}
	return h, alg, digits, period, skew
}

// URI returns the otpauth:// URI to show as a QR code when enrolling.
func (t TOTP) URI(issuer, account string) string {
	_, alg, digits, period, _ := t.params()
	q := url.Values{}
	q.Set("secret", b32.EncodeToString(t.Secret))
	q.Set("issuer", issuer)
	q.Set("algorithm", alg)
	q.Set("digits", fmt.Sprint(digits))
	q.Set("period", fmt.Sprint(int(period/time.Second)))
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// Step returns the time step of at.
func (t TOTP) Step(at time.Time) int64 {
	_, _, _, period, _ := t.params()
	return at.Unix() / int64(period/time.Second)
}

// Code returns the code of the step that contains at.
func (t TOTP) Code(at time.Time) string { return t.code(t.Step(at)) }

func (t TOTP) code(step int64) string {
	h, _, digits, _, _ := t.params()
	mac := hmac.New(h, t.Secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0xf
	v := binary.BigEndian.Uint32(sum[off:]) & 0x7fffffff
	mod := uint32(1)
	for range digits {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", digits, v%mod)
}

// Verify checks code at time at. To stop a code from being used twice,
// pass the step last accepted for this secret (0 if none) and store the
// returned step when ok: a code from that step or an earlier one is
// refused. Limit attempts with a [Limiter] as for passwords.
func (t TOTP) Verify(code string, at time.Time, lastStep int64) (step int64, ok bool) {
	_, _, digits, _, skew := t.params()
	code = strings.ReplaceAll(code, " ", "")
	if len(code) != digits || strings.Trim(code, "0123456789") != "" || len(t.Secret) == 0 {
		return 0, false
	}
	now := t.Step(at)
	match := int64(0)
	found := false
	// Check every step in the window, so the time taken does not depend
	// on which step matches.
	for s := now - int64(skew); s <= now+int64(skew); s++ {
		if subtle.ConstantTimeCompare([]byte(t.code(s)), []byte(code)) == 1 && s > lastStep && !found {
			match, found = s, true
		}
	}
	return match, found
}
