package data

import (
	"testing"
	"time"
	"uuid"
)

func TestFastScanners(t *testing.T) {
	var (
		i64 int64
		i8  int8
		u32 uint32
		f   float64
		b   bool
		ps  *string
		pi  *int64
		pt  *time.Time
		pu  *uuid.UUID
		s   string
	)
	dest := []any{&i64, &i8, &u32, &f, &b, &ps, &pi, &pt, &pu, &s}
	wrapped := fast(dest)
	if wrapped[9] != &s {
		t.Error("*string is wrapped")
	}
	id := uuid.NewV7()
	now := time.Now().In(time.FixedZone("x", 3600))
	for i, src := range []any{int64(-5), []byte("12"), int64(4_000_000_000), "2.5", int64(1), "x", nil, now, id.String()} {
		if err := wrapped[i].(interface{ Scan(any) error }).Scan(src); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	if pt.Location() != time.UTC {
		t.Errorf("time not in UTC: %v", pt)
	}
	if i64 != -5 || i8 != 12 || u32 != 4_000_000_000 || f != 2.5 || !b || ps == nil || *ps != "x" || pi != nil || !pt.Equal(now) || *pu != id {
		t.Errorf("scanned %v %v %v %v %v %v %v %v %v", i64, i8, u32, f, b, ps, pi, pt, pu)
	}
	for _, c := range []struct {
		dest any
		src  any
	}{{&i8, int64(300)}, {&u32, int64(-1)}, {&b, int64(2)}, {&f, true}, {&i64, "nope"}} {
		if err := fast([]any{c.dest})[0].(interface{ Scan(any) error }).Scan(c.src); err == nil {
			t.Errorf("%T from %v accepted", c.dest, c.src)
		}
	}
}

func TestArgs(t *testing.T) {
	s := "v"
	in := []any{1, uint16(2), float32(1.5), &s, (*string)(nil), uuid.Nil(), "keep"}
	out := args(in)
	if out[0] != int64(1) || out[1] != int64(2) || out[2] != float64(1.5) || out[3] != "v" || out[4] != nil ||
		out[5] != uuid.Nil().String() || out[6] != "keep" {
		t.Errorf("args = %#v", out)
	}
	if in[0] != 1 {
		t.Error("the caller's slice changed")
	}
	plain := []any{"a", int64(1)}
	if got := args(plain); &got[0] != &plain[0] {
		t.Error("copied without need")
	}
}
