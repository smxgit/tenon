package cbor

import (
	"encoding/hex"
	"strings"
	"testing"
)

func mustHex(s string) []byte {
	b, err := hex.DecodeString(strings.ReplaceAll(s, " ", ""))
	if err != nil {
		panic(err)
	}
	return b
}

// Examples from RFC 8949, appendix A.
func TestRFCExamples(t *testing.T) {
	for in, want := range map[string]int64{
		"00": 0, "17": 23, "1818": 24, "1903e8": 1000, "1a000f4240": 1000000,
		"1b000000e8d4a51000": 1000000000000, "20": -1, "29": -10, "3863": -100, "3903e7": -1000,
	} {
		v, err := DecodeAll(mustHex(in))
		if err != nil || v.Kind != Int || v.Int != want {
			t.Errorf("%s = %+v %v, want %d", in, v, err, want)
		}
	}
	v, err := DecodeAll(mustHex("a26161016162820203")) // {"a": 1, "b": [2, 3]}
	if err != nil {
		t.Fatal(err)
	}
	a, _ := v.GetText("a")
	b, _ := v.GetText("b")
	if a.Int != 1 || len(b.Items) != 2 || b.Items[1].Int != 3 {
		t.Fatalf("%+v", v)
	}
	v, _ = DecodeAll(mustHex("64 49 45 54 46")) // "IETF"
	if v.Kind != Text || string(v.Bytes) != "IETF" {
		t.Fatalf("%+v", v)
	}
	for in, k := range map[string]Kind{"f4": Bool, "f5": Bool, "f6": Null, "40": Bytes, "80": Array, "a0": Map} {
		if v, err := DecodeAll(mustHex(in)); err != nil || v.Kind != k {
			t.Errorf("%s = %+v %v", in, v, err)
		}
	}
}

func TestRejects(t *testing.T) {
	for name, in := range map[string]string{
		"empty":           "",
		"float":           "f93c00",
		"tag":             "c11a514b67b0",
		"indefinite":      "5f42010243030405ff",
		"undefined":       "f7",
		"non-shortest":    "1817",
		"non-shortest 16": "190017",
		"truncated":       "1a0001",
		"string too long": "5a00010000",
		"bad utf8":        "62c328",
		"duplicate key":   "a2616101616102",
		"bytes key":       "a1410101",
		"array overflow":  "9a7fffffff",
		"trailing":        "0000",
		"deep":            strings.Repeat("81", 20) + "00",
		"int overflow":    "1bffffffffffffffff",
	} {
		if _, err := DecodeAll(mustHex(in)); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestEncoderRoundTrip(t *testing.T) {
	var e Encoder
	e.Map(3)
	e.Int(1)
	e.Int(2)
	e.Int(-7)
	e.ByteString([]byte{1, 2})
	e.Text("k")
	e.Array(2)
	e.Int(1 << 40)
	e.Int(-300)
	v, err := DecodeAll(e.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	kty, _ := v.Get(1)
	alg, _ := v.Get(-7)
	arr, _ := v.GetText("k")
	if kty.Int != 2 || string(alg.Bytes) != "\x01\x02" || arr.Items[0].Int != 1<<40 || arr.Items[1].Int != -300 {
		t.Fatalf("%+v", v)
	}
}

func FuzzDecode(f *testing.F) {
	for _, s := range []string{"a26161016162820203", "a501020326200121582000", "9f00ff", "1b7fffffffffffffff"} {
		f.Add(mustHex(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		v, rest, err := Decode(b)
		if err != nil {
			return
		}
		if len(rest) > len(b) {
			t.Fatal("rest longer than input")
		}
		_ = v
	})
}
