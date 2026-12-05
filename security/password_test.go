package security

import (
	"errors"
	"strings"
	"testing"
)

// fast keeps tests quick; the default is checked separately.
var fast = PBKDF2{Iterations: 1000}

func TestPBKDF2(t *testing.T) {
	enc, err := fast.Hash("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$pbkdf2-sha256$i=1000,l=32$") || SchemeOf(enc) != "pbkdf2-sha256" {
		t.Fatalf("encoding %q", enc)
	}
	if other, _ := fast.Hash("correct horse"); other == enc {
		t.Fatal("salt reused")
	}
	if ok, rehash, err := fast.Verify("correct horse", enc); !ok || rehash || err != nil {
		t.Fatalf("Verify = %v %v %v", ok, rehash, err)
	}
	if ok, _, err := fast.Verify("wrong", enc); ok || err != nil {
		t.Fatalf("wrong password: %v %v", ok, err)
	}
	if ok, rehash, _ := (PBKDF2{Iterations: 2000}).Verify("correct horse", enc); !ok || !rehash {
		t.Fatal("weaker hash not flagged for rehash")
	}
	for _, p := range []string{"", strings.Repeat("x", MaxPasswordBytes+1)} {
		if _, err := fast.Hash(p); !errors.Is(err, ErrPasswordLength) {
			t.Errorf("Hash(len %d) = %v", len(p), err)
		}
		if ok, _, _ := fast.Verify(p, enc); ok {
			t.Errorf("Verify(len %d) accepted", len(p))
		}
	}
}

// TestKnownVector checks interoperability with an independent
// implementation (Python hashlib.pbkdf2_hmac("sha256", b"password",
// b"saltsaltsaltsalt", 1000, 32)).
func TestKnownVector(t *testing.T) {
	enc := "$pbkdf2-sha256$i=1000,l=32$" + b64.EncodeToString([]byte("saltsaltsaltsalt")) + "$" + knownKey
	if ok, _, err := fast.Verify("password", enc); !ok || err != nil {
		t.Fatalf("known vector: %v %v", ok, err)
	}
}

func TestDefaultIterations(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	enc, err := PBKDF2{}.Hash("pw")
	if err != nil || !strings.Contains(enc, "$i=600000,") {
		t.Fatalf("%q %v", enc, err)
	}
}

func TestMalformed(t *testing.T) {
	good, _ := fast.Hash("pw")
	parts := strings.Split(good, "$")
	for _, enc := range []string{
		"", "plain", "$pbkdf2-sha256$i=1000$x", "$pbkdf2-sha256$i=x$" + parts[3] + "$" + parts[4],
		"$pbkdf2-sha256$i=1000000000,l=32$" + parts[3] + "$" + parts[4],
		"$pbkdf2-sha256$i=1000,l=32$!!$" + parts[4],
		"$pbkdf2-sha256$i=1000,l=16$" + parts[3] + "$" + parts[4],
		"$pbkdf2-sha256$i=1000,z=1$" + parts[3] + "$" + parts[4],
		"$pbkdf2-sha256$i=1,i=1000$" + parts[3] + "$" + parts[4],
	} {
		if ok, _, err := fast.Verify("pw", enc); ok || err == nil {
			t.Errorf("%q: %v %v", enc, ok, err)
		}
	}
	if _, _, err := fast.Verify("pw", "$argon2id$v=19$m=1,t=1,p=1$a$b"); !errors.Is(err, ErrUnknownScheme) {
		t.Errorf("foreign scheme: %v", err)
	}
}

// legacy stands for another scheme, such as a starter's.
type legacy struct{}

func (legacy) Scheme() string                         { return "legacy" }
func (legacy) Hash(p string) (string, error)          { return "$legacy$" + p, nil }
func (legacy) Verify(p, e string) (bool, bool, error) { return e == "$legacy$"+p, false, nil }

func TestHashers(t *testing.T) {
	h := Hashers(fast, legacy{})
	if h.Scheme() != "pbkdf2-sha256" {
		t.Fatal(h.Scheme())
	}
	if ok, rehash, err := h.Verify("pw", "$legacy$pw"); !ok || !rehash || err != nil {
		t.Fatalf("older scheme: %v %v %v", ok, rehash, err)
	}
	if ok, rehash, _ := h.Verify("nope", "$legacy$pw"); ok || rehash {
		t.Fatal("wrong password asks for rehash")
	}
	enc, _ := h.Hash("pw")
	if ok, rehash, _ := h.Verify("pw", enc); !ok || rehash {
		t.Fatalf("primary: %v %v", ok, rehash)
	}
	if _, _, err := h.Verify("pw", "$other$x"); !errors.Is(err, ErrUnknownScheme) {
		t.Fatal(err)
	}
}

func FuzzVerify(f *testing.F) {
	good, _ := fast.Hash("pw")
	f.Add("pw", good)
	f.Add("pw", "$pbkdf2-sha256$i=1,l=16$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA")
	f.Fuzz(func(t *testing.T, pw, enc string) {
		if n := strings.Count(enc, "i="); n > 1 || n == 1 && !strings.Contains(enc, "i=1,") && !strings.Contains(enc, "i=1$") {
			return // keep the fuzzer away from large iteration counts
		}
		ok, rehash, err := fast.Verify(pw, enc)
		if err != nil && (ok || rehash) {
			t.Fatal("error with a positive answer")
		}
	})
}

const knownKey = "8nX7hwFEzIB8aPajJTYK8weHQc5Ngz0pFVAKvSu4jQA"
