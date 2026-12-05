package security

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

// TestRFC6238Vectors uses the test vectors of RFC 6238, appendix B.
func TestRFC6238Vectors(t *testing.T) {
	secrets := map[string][]byte{
		"SHA1":   []byte("12345678901234567890"),
		"SHA256": []byte("12345678901234567890123456789012"),
		"SHA512": []byte("1234567890123456789012345678901234567890123456789012345678901234"),
	}
	for _, v := range []struct {
		at   int64
		code map[string]string
	}{
		{59, map[string]string{"SHA1": "94287082", "SHA256": "46119246", "SHA512": "90693936"}},
		{1111111109, map[string]string{"SHA1": "07081804", "SHA256": "68084774", "SHA512": "25091201"}},
		{1111111111, map[string]string{"SHA1": "14050471", "SHA256": "67062674", "SHA512": "99943326"}},
		{1234567890, map[string]string{"SHA1": "89005924", "SHA256": "91819424", "SHA512": "93441116"}},
		{2000000000, map[string]string{"SHA1": "69279037", "SHA256": "90698825", "SHA512": "38618901"}},
		{20000000000, map[string]string{"SHA1": "65353130", "SHA256": "77737706", "SHA512": "47863826"}},
	} {
		for alg, want := range v.code {
			tp := TOTP{Secret: secrets[alg], Algorithm: alg, Digits: 8}
			if got := tp.Code(time.Unix(v.at, 0)); got != want {
				t.Errorf("%s at %d: %s, want %s", alg, v.at, got, want)
			}
		}
	}
}

func TestTOTPVerify(t *testing.T) {
	tp := TOTP{Secret: NewTOTPSecret()}
	now := time.Unix(1_800_000_015, 0)
	code := tp.Code(now)
	if len(code) != 6 {
		t.Fatalf("code %q", code)
	}
	step, ok := tp.Verify(code, now, 0)
	if !ok || step != tp.Step(now) {
		t.Fatalf("Verify = %d %v", step, ok)
	}
	if _, ok := tp.Verify(code, now, step); ok {
		t.Fatal("replayed code accepted")
	}
	// One step of skew either way.
	if _, ok := tp.Verify(tp.Code(now.Add(-30*time.Second)), now, 0); !ok {
		t.Fatal("previous step refused")
	}
	if _, ok := tp.Verify(tp.Code(now.Add(-61*time.Second)), now, 0); ok {
		t.Fatal("code two steps old accepted")
	}
	if _, ok := tp.Verify(code[:3]+" "+code[3:], now, 0); !ok {
		t.Fatal("spaced code refused")
	}
	for _, bad := range []string{"", "12345", "1234567", "12a456", "-12345"} {
		if _, ok := tp.Verify(bad, now, 0); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, ok := (TOTP{}).Verify("000000", now, 0); ok {
		t.Fatal("empty secret accepted")
	}
}

func TestTOTPURI(t *testing.T) {
	tp := TOTP{Secret: []byte("12345678901234567890")}
	u, err := url.Parse(tp.URI("Tenon Notes", "ada@example.com"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "otpauth" || u.Host != "totp" || !strings.HasPrefix(u.Path, "/Tenon Notes:ada@example.com") ||
		q.Get("secret") != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" || q.Get("digits") != "6" || q.Get("period") != "30" {
		t.Fatalf("URI = %s", u)
	}
}

func FuzzTOTPVerify(f *testing.F) {
	f.Add("123456", int64(59))
	f.Fuzz(func(t *testing.T, code string, at int64) {
		tp := TOTP{Secret: []byte("12345678901234567890")}
		if _, ok := tp.Verify(code, time.Unix(at%(1<<40), 0), 0); ok && len(strings.ReplaceAll(code, " ", "")) != 6 {
			t.Fatalf("accepted %q", code)
		}
	})
}
