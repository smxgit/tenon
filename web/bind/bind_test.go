package bind

import (
	"math"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/smxgit/tenon/web"
)

type count int16

func fields(t *testing.T, e *Errors) map[string]string {
	t.Helper()
	err := e.Err()
	if err == nil {
		return nil
	}
	we, ok := err.(*web.Error)
	if !ok || we.Status != 422 {
		t.Fatalf("Err() = %#v", err)
	}
	return we.Fields
}

func TestSources(t *testing.T) {
	r := httptest.NewRequest("POST", "/notes/7?q=go&tag=a&tag=b&empty=", strings.NewReader("title=Hi&done=on"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("X-Token", "t")
	r.AddCookie(&http.Cookie{Name: "theme", Value: "dark"})
	r.SetPathValue("id", "7")

	for name, c := range map[string]struct {
		got  Value
		want Value
	}{
		"path":        {Path(r, "id"), Value{Raw: "7", Set: true, path: true}},
		"path absent": {Path(r, "x"), Value{path: true}},
		"query":       {Query(r, "q"), Value{Raw: "go", Set: true}},
		"query empty": {Query(r, "empty"), Value{Raw: "", Set: true}},
		"form":        {Form(r, "title"), Value{Raw: "Hi", Set: true}},
		"form query":  {Form(r, "q"), Value{Raw: "go", Set: true}},
		"header":      {Header(r, "x-token"), Value{Raw: "t", Set: true}},
		"cookie":      {Cookie(r, "theme"), Value{Raw: "dark", Set: true}},
		"no cookie":   {Cookie(r, "x"), Value{}},
	} {
		if c.got != c.want {
			t.Errorf("%s = %+v, want %+v", name, c.got, c.want)
		}
	}
	if got := QueryAll(r, "tag"); len(got) != 2 || got[1] != "b" {
		t.Errorf("QueryAll = %v", got)
	}
	if got := (Value{}).Or("d"); got != (Value{Raw: "d", Set: true}) {
		t.Errorf("Or = %+v", got)
	}
	if got := (Value{Raw: "", Set: true}).Or("d"); got.Raw != "d" {
		t.Errorf("Or on empty = %+v", got)
	}
	if got := (Value{Raw: " a ", Set: true}).Trim(); got.Raw != "a" {
		t.Errorf("Trim = %+v", got)
	}
}

func TestConversions(t *testing.T) {
	var e Errors
	var (
		i   int
		c   count
		u   uint8
		f   float32
		b   bool
		d   time.Duration
		id  uuid.UUID
		ip  netip.Addr
		s   string
		ss  []string
		bad int
	)
	Int(&e, "i", &i, Value{Raw: "-42", Set: true})
	Int(&e, "c", &c, Value{Raw: "40000", Set: true}) // out of int16
	Uint(&e, "u", &u, Value{Raw: "255", Set: true})
	Float(&e, "f", &f, Value{Raw: "1e39", Set: true}) // overflows float32
	Bool(&e, "b", &b, Value{Raw: "on", Set: true})
	Duration(&e, "d", &d, Value{Raw: "90s", Set: true})
	UUID(&e, "id", &id, Value{Raw: "0190a2b4-7c3d-7e00-8000-000000000001", Set: true})
	Text(&e, "ip", &ip, Value{Raw: "10.0.0.1", Set: true})
	String(&e, "s", &s, Value{Raw: "x", Set: true})
	Strings(&e, "ss", &ss, []string{"a", "b"})
	Int(&e, "bad", &bad, Value{Raw: "x", Set: true})
	Int(&e, "absent", &bad, Value{})

	if i != -42 || u != 255 || !b || d != 90*time.Second || id == (uuid.UUID{}) || ip.String() != "10.0.0.1" || s != "x" || len(ss) != 2 {
		t.Errorf("values: %v %v %v %v %v %v %v %v", i, u, b, d, id, ip, s, ss)
	}
	got := fields(t, &e)
	want := map[string]string{"c": "is out of range", "f": "must be a number", "bad": "must be an integer"}
	if len(got) != len(want) {
		t.Fatalf("errors = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
}

func TestRules(t *testing.T) {
	var e Errors
	Required(&e, "name", "")
	MaxLen(&e, "title", "ééé", 2)
	MinLen(&e, "short", "a", 2)
	MinLen(&e, "skipped", "", 2) // empty is required's business
	Len(&e, "code", "abc", 4)
	MinInt(&e, "page", 0, 1)
	MaxUint(&e, "size", 11, 10)
	MaxFloat(&e, "ratio", 1.5, 1)
	MinItems(&e, "tags", []string{}, 1)
	Email(&e, "email", "Ada <ada@example.com>")
	OneOf(&e, "sort", "size", "name", "date")
	OneOf(&e, "ok", "date", "name", "date")
	Email(&e, "ok2", "ada@example.com")
	Required(&e, "name", "again") // first problem of a field wins

	want := map[string]string{
		"name": "is required", "title": "at most 2 characters", "short": "at least 2 characters",
		"code": "exactly 4 characters", "page": "at least 1", "size": "at most 10", "ratio": "at most 1",
		"tags": "at least 1 items", "email": "must be an email address", "sort": "is not an allowed value",
	}
	got := fields(t, &e)
	if len(got) != len(want) {
		t.Fatalf("errors = %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	var p Errors
	var id int
	Int(&p, "id", &id, Value{Raw: "x", Set: true, path: true})
	if err := p.Err(); err == nil || err.(*web.Error).Status != 404 {
		t.Fatalf("malformed path parameter: %v", err)
	}
	var none Errors
	if none.Err() != nil {
		t.Fatal("empty Errors must give nil")
	}
}

func FuzzConversions(f *testing.F) {
	for _, s := range []string{"0", "-1", "1e308", "NaN", "on", "1h", "", "9223372036854775808"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		var e Errors
		v := Value{Raw: raw, Set: true}
		var (
			i8 int8
			u  uint
			fl float64
			b  bool
			d  time.Duration
			id uuid.UUID
		)
		Int(&e, "i8", &i8, v)
		Uint(&e, "u", &u, v)
		Float(&e, "f", &fl, v)
		Bool(&e, "b", &b, v)
		Duration(&e, "d", &d, v)
		UUID(&e, "id", &id, v)
		if math.IsNaN(fl) || math.IsInf(fl, 0) {
			t.Fatalf("Float accepted %q", raw)
		}
		_ = e.Err()
	})
}
