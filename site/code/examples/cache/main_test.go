package main

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/smxgit/tenon/site/code/sitetest"
)

// Twenty requests at once for one currency make one call to the
// supplier; the next ones use the cache.
func TestOneLoad(t *testing.T) {
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if code, body := sitetest.Get(t, app.URL+"/rates/USD"); code != 200 || body == "" {
				t.Errorf("GET = %d %s", code, body)
			}
		})
	}
	wg.Wait()
	sitetest.Get(t, app.URL+"/rates/USD")
	if n := calls.Load(); n != 1 {
		t.Errorf("supplier called %d times, want 1", n)
	}
	if code, _ := sitetest.Get(t, app.URL+"/rates/XXX"); code != 404 {
		t.Errorf("unknown currency = %d", code)
	}
}

// fake is a supplier that counts its calls and fails when told to.
type fake struct {
	mu    sync.Mutex
	calls int
	fail  bool
}

func (f *fake) get(_ context.Context, _ string) (float64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail {
		return 0, errors.New("supplier down")
	}
	return 1.08, nil
}

// An error is not kept: the next call asks again.
func TestErrorNotKept(t *testing.T) {
	f := &fake{fail: true}
	r := NewRates(time.Minute, f.get)
	if _, err := r.Rate(t.Context(), "USD"); err == nil {
		t.Fatal("no error")
	}
	f.fail = false
	if v, err := r.Rate(t.Context(), "USD"); err != nil || v != 1.08 || f.calls != 2 {
		t.Errorf("v=%v err=%v calls=%d", v, err, f.calls)
	}
}

// An entry expires after its TTL.
func TestTTL(t *testing.T) {
	f := &fake{}
	r := NewRates(50*time.Millisecond, f.get)
	r.Rate(t.Context(), "USD")
	r.Rate(t.Context(), "USD")
	time.Sleep(80 * time.Millisecond)
	r.Rate(t.Context(), "USD")
	if f.calls != 2 {
		t.Errorf("calls = %d, want 2", f.calls)
	}
}

// Above MaxEntries, the entry used least recently goes.
func TestMaxEntries(t *testing.T) {
	f := &fake{}
	r := NewRates(time.Minute, f.get)
	for i := range 101 {
		r.Rate(t.Context(), string(rune('A'+i/26%26))+string(rune('A'+i%26))+"X")
	}
	if n := r.cache.Len(); n != 100 {
		t.Errorf("len = %d, want 100", n)
	}
	r.Rate(t.Context(), "AAX") // the first one, evicted
	if f.calls != 102 {
		t.Errorf("calls = %d, want 102", f.calls)
	}
}
