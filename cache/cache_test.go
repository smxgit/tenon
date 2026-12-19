package cache

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// counter returns a loader that counts its calls and returns v.
func counter[V any](v V) (func(context.Context) (V, error), *atomic.Int32) {
	n := new(atomic.Int32)
	return func(context.Context) (V, error) { n.Add(1); return v, nil }, n
}

func TestGetLoadsOnce(t *testing.T) {
	c := New[string, int](Options{MaxEntries: 10})
	load, n := counter(7)
	for range 2 {
		if v, err := c.Get(t.Context(), "a", load); v != 7 || err != nil {
			t.Fatalf("%v %v", v, err)
		}
	}
	if n.Load() != 1 {
		t.Errorf("%d loads", n.Load())
	}
}

func TestErrorNotCached(t *testing.T) {
	c := New[string, int](Options{MaxEntries: 10})
	boom := errors.New("boom")
	calls := 0
	load := func(context.Context) (int, error) { calls++; return 0, boom }
	for range 2 {
		if _, err := c.Get(t.Context(), "a", load); !errors.Is(err, boom) {
			t.Fatal(err)
		}
	}
	if calls != 2 || c.Len() != 0 {
		t.Errorf("calls %d, len %d", calls, c.Len())
	}
}

func TestExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New[string, int](Options{TTL: time.Minute, MaxEntries: 10})
		load, n := counter(1)
		c.Get(t.Context(), "a", load)
		time.Sleep(59 * time.Second)
		c.Get(t.Context(), "a", load)
		time.Sleep(2 * time.Second)
		c.Get(t.Context(), "a", load)
		if n.Load() != 2 {
			t.Errorf("%d loads", n.Load())
		}
	})
}

func TestLRU(t *testing.T) {
	c := New[string, int](Options{MaxEntries: 2})
	loads := map[string]int{}
	get := func(k string) {
		c.Get(t.Context(), k, func(context.Context) (int, error) { loads[k]++; return 0, nil })
	}
	get("a")
	get("b")
	get("a")
	get("c") // evicts b, used least recently
	get("a")
	get("b")
	if loads["a"] != 1 || loads["b"] != 2 || c.Len() != 2 {
		t.Errorf("loads %v, len %d", loads, c.Len())
	}
}

func TestSweepWhenFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New[string, int](Options{TTL: time.Minute, MaxEntries: 3})
		c.Set("a", 1)
		c.Set("b", 2)
		c.Set("c", 3)
		time.Sleep(30 * time.Second)
		c.Get(t.Context(), "c", nil) // c used most recently, but older than d
		c.Set("d", 4)                // full: evicts a, the least recently used
		time.Sleep(31 * time.Second) // b and c expired, d not
		c.Set("e", 5)                // full: the sweep drops b and c
		if c.Len() != 2 {
			t.Errorf("len %d", c.Len())
		}
		load, n := counter(0)
		c.Get(t.Context(), "d", load)
		c.Get(t.Context(), "e", load)
		if n.Load() != 0 {
			t.Errorf("d or e evicted")
		}
	})
}

func TestSingleLoadConcurrent(t *testing.T) {
	c := New[string, int](Options{MaxEntries: 10})
	release := make(chan struct{})
	var n atomic.Int32
	load := func(context.Context) (int, error) { n.Add(1); <-release; return 9, nil }
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for range 50 {
		wg.Go(func() {
			if v, err := c.Get(t.Context(), "k", load); v != 9 || err != nil {
				errs <- errors.New("bad result")
			}
		})
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if n.Load() != 1 {
		t.Errorf("%d loads", n.Load())
	}
}

// block returns a loader that signals its start and waits for release.
func block(v int) (load func(context.Context) (int, error), started, release chan struct{}) {
	started, release = make(chan struct{}), make(chan struct{})
	return func(ctx context.Context) (int, error) {
		close(started)
		<-release
		return v, ctx.Err()
	}, started, release
}

func TestWaiterCancelled(t *testing.T) {
	c := New[string, int](Options{MaxEntries: 10})
	load, started, release := block(3)
	first := make(chan int)
	go func() { v, _ := c.Get(context.Background(), "k", load); first <- v }()
	<-started
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Get(ctx, "k", load); !errors.Is(err, context.Canceled) {
		t.Errorf("waiter: %v", err)
	}
	close(release)
	if v := <-first; v != 3 {
		t.Errorf("first got %d", v)
	}
}

func TestDeleteDuringLoad(t *testing.T) {
	for name, change := range map[string]func(c *Cache[string, int]){
		"delete": func(c *Cache[string, int]) { c.Delete("k") },
		"clear":  func(c *Cache[string, int]) { c.Clear() },
		"set":    func(c *Cache[string, int]) { c.Set("k", 42) },
	} {
		c := New[string, int](Options{MaxEntries: 10})
		load, started, release := block(1)
		done := make(chan struct{})
		go func() { c.Get(context.Background(), "k", load); close(done) }()
		<-started
		change(c)
		close(release)
		<-done
		load2, n := counter(2)
		v, _ := c.Get(t.Context(), "k", load2)
		want, wantLoads := 2, int32(1)
		if name == "set" {
			want, wantLoads = 42, 0
		}
		if v != want || n.Load() != wantLoads {
			t.Errorf("%s: got %d after %d loads", name, v, n.Load())
		}
	}
}

func TestLoadPanics(t *testing.T) {
	c := New[string, int](Options{MaxEntries: 10})
	started, release := make(chan struct{}), make(chan struct{})
	load := func(context.Context) (int, error) { close(started); <-release; panic("boom") }
	recovered := make(chan any)
	go func() {
		defer func() { recovered <- recover() }()
		c.Get(context.Background(), "k", load)
	}()
	<-started
	waiter := make(chan error)
	go func() { _, err := c.Get(context.Background(), "k", load); waiter <- err }()
	time.Sleep(20 * time.Millisecond)
	close(release)
	if r := <-recovered; r != "boom" {
		t.Errorf("recovered %v", r)
	}
	if err := <-waiter; !errors.Is(err, ErrLoadPanicked) {
		t.Errorf("waiter got %v", err)
	}
	load2, n := counter(5)
	if v, _ := c.Get(t.Context(), "k", load2); v != 5 || n.Load() != 1 {
		t.Errorf("after panic: %d", v)
	}
}

func TestNewPanics(t *testing.T) {
	for _, o := range []Options{{MaxEntries: 0}, {TTL: -1, MaxEntries: 1}} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%+v did not panic", o)
				}
			}()
			New[int, int](o)
		}()
	}
}

// The caller that starts a load gives up on its own deadline, and the
// load is cancelled once no caller waits for it.
func TestStarterGivesUp(t *testing.T) {
	c := New[string, int](Options{MaxEntries: 10})
	cancelled := make(chan struct{})
	load := func(ctx context.Context) (int, error) {
		<-ctx.Done()
		close(cancelled)
		return 0, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error)
	go func() { _, err := c.Get(ctx, "k", load); done <- err }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("starter: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the starter did not give up")
	}
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("the load was not cancelled")
	}
	load2, n := counter(8)
	if v, err := c.Get(t.Context(), "k", load2); v != 8 || err != nil || n.Load() != 1 {
		t.Errorf("after: %d %v", v, err)
	}
}

// The load keeps running while one caller still waits.
func TestLoadOutlivesStarter(t *testing.T) {
	c := New[string, int](Options{MaxEntries: 10})
	load, started, release := block(6)
	ctx, cancel := context.WithCancel(context.Background())
	first := make(chan error)
	go func() { _, err := c.Get(ctx, "k", load); first <- err }()
	<-started
	second := make(chan int)
	go func() { v, _ := c.Get(context.Background(), "k", load); second <- v }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("first: %v", err)
	}
	close(release)
	if v := <-second; v != 6 {
		t.Errorf("second got %d", v)
	}
}
