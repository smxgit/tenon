package security

import (
	"context"
	"encoding/json/v2"
	"github.com/smxgit/tenon/web"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

// rig runs requests through the Sessions middleware with a fake clock.
type rig struct {
	t     *testing.T
	store *MemoryStore
	clock *clock
	h     http.Handler
}

func newRig(t *testing.T, handler func(s *Session, w http.ResponseWriter)) *rig {
	t.Helper()
	c := &clock{time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)}
	store := NewMemoryStore()
	store.now = c.now
	mw, err := Sessions(SessionOptions{
		SessionConfig: SessionConfig{IdleTimeout: 2 * time.Hour, AbsoluteTimeout: 24 * time.Hour},
		Store:         store, Now: c.now,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &rig{t: t, store: store, clock: c, h: mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler(SessionOf(r.Context()), w)
	}))}
}

// do sends a request with cookie (may be empty) and returns the response
// and the session cookie it set, if any.
func (rg *rig) do(cookie string) (*httptest.ResponseRecorder, *http.Cookie) {
	r := httptest.NewRequest("GET", "https://app.example/", nil)
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: "__Host-session", Value: cookie})
	}
	rec := httptest.NewRecorder()
	rg.h.ServeHTTP(rec, r)
	for _, c := range rec.Result().Cookies() {
		if c.Name == "__Host-session" {
			return rec, c
		}
	}
	return rec, nil
}

func TestSessionLifecycle(t *testing.T) {
	var action string
	rg := newRig(t, func(s *Session, w http.ResponseWriter) {
		switch action {
		case "set":
			s.Set("user", "ada")
		case "read":
			v, _ := s.Get("user")
			w.Write([]byte(v))
		case "renew":
			s.Renew()
			w.WriteHeader(204)
		case "destroy":
			s.Destroy()
		}
	})

	action = "read"
	if _, c := rg.do(""); c != nil || rg.store.Len() != 0 {
		t.Fatal("an untouched session was stored")
	}

	action = "set"
	rec, c := rg.do("")
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.MaxAge != 86400 {
		t.Fatalf("cookie = %+v", c)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("session cookie response is cacheable")
	}
	for k := range rg.store.records {
		if k == c.Value || strings.Contains(string(rg.store.records[k].data), c.Value) {
			t.Fatal("the store holds the token")
		}
	}
	token := c.Value

	action = "read"
	rec, c2 := rg.do(token)
	if rec.Body.String() != "ada" || c2 != nil {
		t.Fatalf("read = %q, cookie %v", rec.Body.String(), c2)
	}

	action = "renew"
	_, c3 := rg.do(token)
	if c3 == nil || c3.Value == token {
		t.Fatal("Renew kept the token")
	}
	action = "read"
	if rec, _ := rg.do(token); rec.Body.String() != "" {
		t.Fatal("old token still valid after Renew")
	}
	if rec, _ := rg.do(c3.Value); rec.Body.String() != "ada" {
		t.Fatal("Renew lost the values")
	}

	action = "destroy"
	_, c4 := rg.do(c3.Value)
	if c4 == nil || c4.MaxAge != -1 {
		t.Fatalf("destroy cookie = %+v", c4)
	}
	action = "read"
	if rec, _ := rg.do(c3.Value); rec.Body.String() != "" || rg.store.Len() != 0 {
		t.Fatal("session survives Destroy")
	}
}

func TestSessionExpiry(t *testing.T) {
	var write bool
	rg := newRig(t, func(s *Session, w http.ResponseWriter) {
		if write {
			s.Set("k", "v")
		}
		v, _ := s.Get("k")
		w.Write([]byte(v))
	})
	write = true
	_, c := rg.do("")
	write = false

	// Activity within the idle timeout keeps the session alive...
	for range 20 {
		rg.clock.t = rg.clock.t.Add(110 * time.Minute)
		if rec, _ := rg.do(c.Value); rec.Body.String() != "v" {
			if rg.clock.t.Sub(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)) < 24*time.Hour {
				t.Fatalf("session lost at %v", rg.clock.t)
			}
			// ...until the absolute timeout.
			return
		}
	}
	t.Fatal("absolute timeout not applied")
}

func TestSessionIdle(t *testing.T) {
	rg := newRig(t, func(s *Session, w http.ResponseWriter) {
		if _, ok := s.Get("k"); !ok {
			s.Set("k", "v")
			return
		}
		w.Write([]byte("found"))
	})
	_, c := rg.do("")
	rg.clock.t = rg.clock.t.Add(2*time.Hour + time.Second)
	if rec, _ := rg.do(c.Value); rec.Body.String() == "found" {
		t.Fatal("idle timeout not applied")
	}
}

func TestSessionValuesAndLimits(t *testing.T) {
	type cart struct{ Items []string }
	var err error
	rg := newRig(t, func(s *Session, w http.ResponseWriter) {
		if c, ok := GetValue[cart](s, "cart"); ok {
			w.Write([]byte(strings.Join(c.Items, ",")))
			return
		}
		err = SetValue(s, "cart", cart{Items: []string{"a", "b"}})
		s.Set("big", strings.Repeat("x", 100))
	})
	_, c := rg.do("")
	if err != nil {
		t.Fatal(err)
	}
	if rec, _ := rg.do(c.Value); rec.Body.String() != "a,b" {
		t.Fatalf("typed value = %q", rec.Body.String())
	}

	huge := newRig(t, func(s *Session, w http.ResponseWriter) { s.Set("big", strings.Repeat("x", maxRecord)) })
	if _, c := huge.do(""); c != nil || huge.store.Len() != 0 {
		t.Fatal("oversized session stored")
	}
}

func TestSessionOptions(t *testing.T) {
	for _, o := range []SessionConfig{{}, {IdleTimeout: time.Hour}, {IdleTimeout: 2 * time.Hour, AbsoluteTimeout: time.Hour}} {
		if _, err := Sessions(SessionOptions{SessionConfig: o}); err == nil {
			t.Errorf("%+v accepted", o)
		}
	}
	mw, _ := Sessions(SessionOptions{SessionConfig: SessionConfig{IdleTimeout: time.Hour, AbsoluteTimeout: time.Hour}, Insecure: true})
	rec := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { SessionOf(r.Context()).Set("a", "b") })).
		ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	c := rec.Result().Cookies()
	if len(c) != 1 || c[0].Name != "session" || c[0].Secure {
		t.Fatalf("dev cookie = %+v", c)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("SessionOf outside the middleware did not panic")
		}
	}()
	SessionOf(context.Background())
}

func FuzzSessionCookie(f *testing.F) {
	f.Add("session=abc; __Host-session=" + strings.Repeat("A", 43))
	f.Add("__Host-session=" + strings.Repeat("_", 43) + "; __Host-session=x")
	rg := newRig(&testing.T{}, func(s *Session, w http.ResponseWriter) {
		if v, ok := s.Get("k"); ok {
			w.Write([]byte(v))
		}
	})
	f.Fuzz(func(t *testing.T, header string) {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Cookie", header)
		rec := httptest.NewRecorder()
		rg.h.ServeHTTP(rec, r)
		if rec.Body.Len() != 0 || len(rec.Result().Cookies()) != 0 {
			t.Fatalf("forged cookie %q reached a session", header)
		}
	})
}

// TestRecordJSON checks the hand-written record codec against
// encoding/json/v2, both ways.
func TestRecordJSON(t *testing.T) {
	for _, r := range []record{
		{},
		{Values: map[string]string{"b": "2", "a": "<1>", "é": " "}, Created: -5, Seen: 1 << 40},
	} {
		got, err := r.marshal()
		if err != nil {
			t.Fatal(err)
		}
		want, err := json.Marshal(r, json.Deterministic(true))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("marshal = %s, want %s", got, want)
		}
		var back record
		if err := back.unmarshal(got); err != nil {
			t.Fatal(err)
		}
		again, _ := back.marshal()
		if string(again) != string(got) {
			t.Errorf("round trip = %s, want %s", again, got)
		}
	}
	var r record
	for _, bad := range []string{``, `[]`, `{"v":1}`, `{"c":"x"}`, `{"v":{"a":1}}`, `{`} {
		if err := r.unmarshal([]byte(bad)); err == nil {
			t.Errorf("unmarshal(%q) accepted", bad)
		}
	}
}

func FuzzRecord(f *testing.F) {
	f.Add([]byte(`{"v":{"a":"b"},"c":1,"s":2}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var r record
		if r.unmarshal(data) != nil {
			return
		}
		b, err := r.marshal()
		if err != nil {
			return // invalid UTF-8 in a value, refused on the way out
		}
		var back record
		if err := back.unmarshal(b); err != nil {
			t.Fatalf("own output %s refused: %v", b, err)
		}
	})
}

// A response that sets the session cookie gets no ETag, so that a 304
// never stands for it.
func TestSessionNoETag(t *testing.T) {
	rg := newRig(t, func(s *Session, w http.ResponseWriter) {
		s.Set("user", "ada")
		w.Write([]byte("hello"))
	})
	rg.h = func(h http.Handler) http.Handler {
		mw, _ := Sessions(SessionOptions{
			SessionConfig: SessionConfig{IdleTimeout: 2 * time.Hour, AbsoluteTimeout: 24 * time.Hour},
			Store:         rg.store, Now: rg.clock.now,
		})
		return mw(web.ETag()(h))
	}(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		SessionOf(r.Context()).Set("user", "ada")
		w.Write([]byte("hello"))
	}))
	rec, c := rg.do("")
	if c == nil || rec.Header().Get("ETag") != "" || rec.Body.String() != "hello" {
		t.Errorf("cookie %v, ETag %q, body %q", c, rec.Header().Get("ETag"), rec.Body.String())
	}
}
