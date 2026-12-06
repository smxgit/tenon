package sign

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestKeyRoundTrip(t *testing.T) {
	k, err := Generate()
	if err != nil {
		t.Fatal(err)
	}
	if len(k.ID) != 16 {
		t.Errorf("id %q", k.ID)
	}
	text := k.Marshal()
	if !bytes.HasPrefix(text, []byte("tenon-signing-key v1\n")) {
		t.Errorf("format:\n%s", text)
	}
	// A CI secret often comes with CRLF and surrounding blank lines.
	messy := "\r\n" + strings.ReplaceAll(string(text), "\n", "\r\n") + "\n\n"
	k2, err := ParsePrivate([]byte(messy))
	if err != nil {
		t.Fatal(err)
	}
	if k2.ID != k.ID {
		t.Errorf("id %s, want %s", k2.ID, k.ID)
	}
	s, err := k2.Sign(ContextSums, []byte("sums"))
	if err != nil {
		t.Fatal(err)
	}
	if s.Format != "tenon-signature v1" || s.Key != k.ID || s.Ed25519 == "" || s.MLDSA == "" {
		t.Errorf("signature %+v", s)
	}
	ring := Ring{k.Public()}
	ring2, err := ParseRing(ring.Marshal())
	if err != nil {
		t.Fatal(err)
	}
	got, err := ring2.Verify(ContextSums, []byte("sums"), s)
	if err != nil || got.ID != k.ID {
		t.Errorf("verify: %v %s", err, got.ID)
	}
}

func TestVerifyRejects(t *testing.T) {
	k, _ := Generate()
	other, _ := Generate()
	ring := Ring{k.Public()}
	s, _ := k.Sign(ContextSums, []byte("sums"))
	os, _ := other.Sign(ContextSums, []byte("sums"))
	mixed := s
	mixed.MLDSA = func() string { x, _ := k.Sign(ContextSums, []byte("other")); return x.MLDSA }()
	mixed2 := s
	mixed2.Ed25519 = func() string { x, _ := k.Sign(ContextSums, []byte("other")); return x.Ed25519 }()
	badFormat := s
	badFormat.Format = "tenon-signature v2"
	for name, c := range map[string]struct {
		ctx string
		msg string
		sig Signature
	}{
		"message":     {ContextSums, "sumz", s},
		"context":     {ContextImage, "sums", s},
		"foreign key": {ContextSums, "sums", os},
		"bad ml-dsa":  {ContextSums, "sums", mixed},
		"bad ed25519": {ContextSums, "sums", mixed2},
		"format":      {ContextSums, "sums", badFormat},
		"not base64":  {ContextSums, "sums", Signature{Format: s.Format, Key: s.Key, Ed25519: "!!", MLDSA: s.MLDSA}},
	} {
		if _, err := ring.Verify(c.ctx, []byte(c.msg), c.sig); err == nil {
			t.Errorf("%s: verified", name)
		}
	}
}

func TestRingRetired(t *testing.T) {
	a, _ := Generate()
	b, _ := Generate()
	pa := a.Public()
	pa.Retired = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	text := Ring{pa, b.Public()}.Marshal()
	if !strings.Contains(string(text), "retired 2026-12-01\n") {
		t.Errorf("ring:\n%s", text)
	}
	r, err := ParseRing(text)
	if err != nil {
		t.Fatal(err)
	}
	if len(r) != 2 || !r[0].Retired.Equal(pa.Retired) || !r[1].Retired.IsZero() || r[0].ID != a.ID || r[1].ID != b.ID {
		t.Errorf("ring %+v", r)
	}
}

func TestParseErrors(t *testing.T) {
	k, _ := Generate()
	pub := string(Ring{k.Public()}.Marshal())
	for name, text := range map[string]string{
		"empty":     "",
		"version":   strings.Replace(pub, "v1", "v2", 1),
		"wrong id":  strings.Replace(pub, "key "+k.ID, "key 0000000000000000", 1),
		"unknown":   pub + "colour blue\n",
		"bad date":  pub + "retired yesterday\n",
		"private":   string(k.Marshal()),
		"no ml-dsa": strings.Join(slicesFilter(strings.Split(pub, "\n"), "ml-dsa-65 "), "\n"),
	} {
		if _, err := ParseRing([]byte(text)); err == nil {
			t.Errorf("ring %s: no error", name)
		}
	}
	priv := string(k.Marshal())
	for name, text := range map[string]string{
		"public":   pub,
		"wrong id": strings.Replace(priv, "id "+k.ID, "id 0000000000000000", 1),
		"short":    strings.Replace(priv, "ed25519 ", "ed25519 AAAA", 1),
	} {
		if _, err := ParsePrivate([]byte(text)); err == nil {
			t.Errorf("private %s: no error", name)
		}
	}
}

// TestParseErrorHidesSecret: a malformed key never shows its seeds in an
// error, which CI logs would keep.
func TestParseErrorHidesSecret(t *testing.T) {
	k, _ := Generate()
	text := string(k.Marshal())
	seed := strings.Fields(strings.Split(text, "\n")[3])[1]
	for _, bad := range []string{
		strings.Replace(text, "ml-dsa-65 ", "ml-dsa-65\t", 1),
		strings.Replace(text, "ml-dsa-65 ", "ml-dsa-65:", 1),
		strings.Replace(text, "ml-dsa-65 ", "", 1),
	} {
		_, err := ParsePrivate([]byte(bad))
		if err == nil || strings.Contains(err.Error(), seed[:12]) {
			t.Errorf("error %v", err)
		}
	}
}

func slicesFilter(lines []string, prefix string) []string {
	var out []string
	for _, l := range lines {
		if !strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return out
}

func FuzzParseRing(f *testing.F) {
	k, _ := Generate()
	f.Add(Ring{k.Public()}.Marshal())
	f.Add([]byte("tenon-public-key v1\n\nkey x\nretired 2026-01-01\n"))
	f.Fuzz(func(t *testing.T, b []byte) { ParseRing(b) })
}

func FuzzParsePrivate(f *testing.F) {
	k, _ := Generate()
	f.Add(k.Marshal())
	f.Fuzz(func(t *testing.T, b []byte) { ParsePrivate(b) })
}
