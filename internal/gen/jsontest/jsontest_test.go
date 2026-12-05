package jsontest

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"math"
	"math/rand/v2"
	"testing"
	"time"
	"uuid"
)

// encode runs a generated encoder with opts.
func encode[T any](t *testing.T, f func(*jsontext.Encoder, *T) error, v *T, opts ...json.Options) ([]byte, error) {
	t.Helper()
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf, opts...)
	if err := f(enc, v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// decode runs a generated decoder on data, refusing trailing data.
func decode[T any](f func(*jsontext.Decoder, *T) error, data []byte, opts ...json.Options) (T, error) {
	var v T
	dec := jsontext.NewDecoder(bytes.NewReader(data), opts...)
	if err := f(dec, &v); err != nil {
		return v, err
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		return v, errTrailing
	}
	return v, nil
}

var errTrailing = &json.SemanticError{}

func randString(r *rand.Rand) string {
	const alphabet = "ab<>&\"\\ é \x01z"
	runes := []rune(alphabet)
	n := r.IntN(6)
	out := make([]rune, n)
	for i := range out {
		out[i] = runes[r.IntN(len(runes))]
	}
	return string(out)
}

func randFloat(r *rand.Rand) float64 {
	switch r.IntN(5) {
	case 0:
		return 0
	case 1:
		return r.NormFloat64() * 1e-9
	case 2:
		return r.NormFloat64() * 1e25
	case 3:
		return math.Float64frombits(r.Uint64()&^(0x7ff<<52) | uint64(r.IntN(0x7fe))<<52)
	}
	return float64(r.IntN(2000)-1000) / 8
}

func randFloat32(r *rand.Rand) float32 {
	switch r.IntN(4) {
	case 0:
		return float32(r.NormFloat64() * 1e-8)
	case 1:
		return float32(r.NormFloat64() * 1e22)
	case 2:
		return math.Float32frombits(r.Uint32()&^(0xff<<23) | uint32(r.IntN(0xfe))<<23)
	}
	return float32(r.IntN(2000)-1000) / 8
}

func randBasics(r *rand.Rand) Basics {
	b := Basics{
		B: r.IntN(2) == 0, S: randString(r), I: int(r.Int64()), I8: int8(r.Int()), I16: int16(r.Int()),
		I32: int32(r.Int()), I64: -r.Int64(), U: uint(r.Uint64()), U8: uint8(r.Uint32()), U16: uint16(r.Uint32()),
		U32: r.Uint32(), U64: r.Uint64(), F32: randFloat32(r), F64: randFloat(r),
		St: Status(randString(r)), Lv: Level(r.IntN(256) - 128),
		Arr: [3]int{r.Int(), -r.Int(), 0}, BArr: [4]byte{byte(r.Uint32()), 1, 2, 255},
	}
	if r.IntN(3) > 0 {
		b.Raw = []byte(randString(r))
	}
	return b
}

func randTree(r *rand.Rand, depth int) Tree {
	t := Tree{
		Embedded: Embedded{E1: randString(r), E2: r.IntN(100)},
		ID:       uuid.UUID{byte(r.Uint32()), 2, 3},
		At:       time.Unix(r.Int64N(1e10), r.Int64N(1e9)).In(time.FixedZone("x", (r.IntN(48)-24)*1800)),
		Opt:      []string{"", "x"}[r.IntN(2)],
		Matrix:   [][]float64{{randFloat(r)}, nil, {}},
		Skip:     "never",
	}
	t.Anon.A, t.Anon.B = r.IntN(9), -r.IntN(9)
	if r.IntN(2) == 0 {
		t.PtrEmbedded = &PtrEmbedded{P1: randString(r)}
	}
	if r.IntN(2) == 0 {
		n := r.IntN(10)
		t.Ptr = &n
		s := []string{"", "s"}[r.IntN(2)]
		t.PtrS = &s
	}
	if r.IntN(2) == 0 {
		t.ByName = map[string]Inner{randString(r): {Name: "a", N: r.IntN(2)}, "b": {}}
		t.ByLevel = map[Level]string{Level(r.IntN(200) - 100): "x", 10: "y", 2: "z"}
		t.ByU = map[uint16]bool{uint16(r.Uint32()): true}
	}
	if r.IntN(2) == 0 {
		t.Zero = Inner{Name: "z"}
		t.ZeroTime = t.At
	}
	if r.IntN(3) == 0 {
		t.Any = map[string]any{"k": []any{1.5, "s", nil, true}}
	}
	if depth > 0 {
		if r.IntN(2) == 0 {
			next := randTree(r, depth-1)
			t.Next = &next
		}
		for range r.IntN(3) {
			t.Kids = append(t.Kids, randTree(r, depth-1))
		}
	}
	return t
}

func checkEncode[T any](t *testing.T, f func(*jsontext.Encoder, *T) error, v T) {
	t.Helper()
	for _, opts := range [][]json.Options{{json.Deterministic(true)}, {json.Deterministic(true), jsontext.EscapeForHTML(true)}} {
		want, wantErr := json.Marshal(v, opts...)
		got, err := encode(t, f, &v, opts...)
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("error %v, json/v2 %v", err, wantErr)
		}
		if err != nil {
			continue
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("encode differs\n got: %s\nwant: %s", got, want)
		}
	}
}

func checkDecode[T any](t *testing.T, f func(*jsontext.Decoder, *T) error, data []byte) {
	t.Helper()
	for _, reject := range []bool{false, true} {
		got, err := decode(f, data, json.RejectUnknownMembers(reject))
		var want T
		wantErr := json.Unmarshal(data, &want, json.RejectUnknownMembers(reject))
		if (err != nil) != (wantErr != nil) {
			t.Fatalf("reject=%v %s: error %v, json/v2 %v", reject, data, err, wantErr)
		}
		if err != nil {
			continue
		}
		g, _ := json.Marshal(got, json.Deterministic(true))
		w, _ := json.Marshal(want, json.Deterministic(true))
		if !bytes.Equal(g, w) {
			t.Fatalf("reject=%v decode of %s differs\n got: %s\nwant: %s", reject, data, g, w)
		}
	}
}

func TestMatchesJSONv2(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 300 {
		b := randBasics(r)
		checkEncode(t, tenonEncodeBasics, b)
		data, _ := json.Marshal(b)
		checkDecode(t, tenonDecodeBasics, data)

		tr := randTree(r, 2)
		checkEncode(t, tenonEncodeTree, tr)
		data, _ = json.Marshal(tr)
		checkDecode(t, tenonDecodeTree, data)

		list := []Tree{tr, {}}
		checkEncode(t, tenonEncodeSliceTree, list)
		checkEncode(t, tenonEncodePtrTree, &tr)
		levels := map[string][]Level{"a": {1, -2}, "b": nil}
		checkEncode(t, tenonEncodeMapStringSliceLevel, levels)
	}
	var nilList []Tree
	checkEncode(t, tenonEncodeSliceTree, nilList)
	var nilTree *Tree
	checkEncode(t, tenonEncodePtrTree, nilTree)
}

func TestDecodeEdgeCases(t *testing.T) {
	for _, s := range []string{
		`null`, `{}`, `[]`, `"x"`, `{"B":null,"S":null,"Raw":null,"Arr":null}`,
		`{"I8":128}`, `{"I8":-128}`, `{"U8":-1}`, `{"I":1.0}`, `{"I":1e2}`, `{"F32":1e39}`, `{"F64":1e400}`,
		`{"Raw":"AQ"}`, `{"Raw":"AQ=="}`, `{"Raw":"_w=="}`, `{"Arr":[1,2]}`, `{"Arr":[1,2,3,4]}`, `{"BArr":"AQID"}`, `{"BArr":"AQIDBA=="}`,
		`{"S":"a","S":"b"}`, `{"s":"a"}`, `{"Unknown":{"deep":[1,{"x":2}]}}`, `{"B":"true"}`, `{"S":1}`, `{"St":"x"}`, `{"Lv":300}`,
		`{"I":1} x`, `{"I":1`, `{"U64":18446744073709551615}`, `{"U64":18446744073709551616}`,
	} {
		checkDecode(t, tenonDecodeBasics, []byte(s))
	}
	for _, s := range []string{
		`{"e2":1,"E1":"a","p1":"p"}`, `{"E2":1}`, `{"Embedded":{}}`, `{"by_level":{"x":"a"}}`, `{"by_level":{"1":"a","-3":"b"}}`,
		`{"by_u":{"70000":true}}`, `{"next":null,"kids":null,"by_name":null}`, `{"ptr":null,"ptr_s":"x"}`,
		`{"id":"not-a-uuid"}`, `{"at":"2020-01-02T03:04:05Z"}`, `{"at":"bad"}`, `{"Skip":"x"}`, `{"-":"d"}`,
		`{"anon":{"A":1,"C":2}}`, `{"any":{"x":[1]}}`, `{"matrix":[[1],[2,3],null]}`, `{"kids":[{"kids":[{}]}]}`,
	} {
		checkDecode(t, tenonDecodeTree, []byte(s))
	}
}

func FuzzDecodeTree(f *testing.F) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 5 {
		data, _ := json.Marshal(randTree(r, 1))
		f.Add(data)
	}
	f.Add([]byte(`{"e2":1,"p1":"p","by_level":{"2":"x"}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		checkDecode(t, tenonDecodeTree, data)
		checkDecode(t, tenonDecodeBasics, data)
	})
}
