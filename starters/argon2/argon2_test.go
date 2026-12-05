package argon2

import (
	"strings"
	"testing"
)

var small = Argon2{Memory: 64, Time: 1, Threads: 1}

func TestArgon2(t *testing.T) {
	enc, err := small.Hash("correct horse")
	if err != nil || !strings.HasPrefix(enc, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("%q %v", enc, err)
	}
	if ok, rehash, err := small.Verify("correct horse", enc); !ok || rehash || err != nil {
		t.Fatalf("%v %v %v", ok, rehash, err)
	}
	if ok, _, _ := small.Verify("wrong", enc); ok {
		t.Fatal("wrong password accepted")
	}
	if ok, rehash, _ := (Argon2{Memory: 128, Time: 1, Threads: 1}).Verify("correct horse", enc); !ok || !rehash {
		t.Fatal("weaker hash not flagged")
	}
	if New().Scheme() != "argon2id" {
		t.Fatal(New().Scheme())
	}
}

// TestReferenceVector checks a hash made by the reference implementation
// (argon2 CLI, and OpenSSL agrees: echo -n password | argon2 somesaltsomesalt -id -t 2 -m 6 -p 1 -l 32).
func TestReferenceVector(t *testing.T) {
	enc := "$argon2id$v=19$m=64,t=2,p=1$c29tZXNhbHRzb21lc2FsdA$" + referenceKey
	if ok, _, err := small.Verify("password", enc); !ok || err != nil {
		t.Fatalf("%v %v", ok, err)
	}
}

func TestMalformed(t *testing.T) {
	for _, enc := range []string{
		"", "$argon2i$v=19$m=64,t=1,p=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=16$m=64,t=1,p=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=99999999,t=1,p=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=64,t=1$AAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=64,t=1,p=1$!$AAAAAAAAAAAAAAAAAAAAAA",
	} {
		if ok, _, err := small.Verify("pw", enc); ok || err == nil {
			t.Errorf("%q: %v %v", enc, ok, err)
		}
	}
}

const referenceKey = "Gpj7qOY5RCXJvcMzqcdQqvgR3wcPX7SleI4c9NtXk6E"
