package security

import (
	"net/netip"
	"sync"
	"time"
)

// Limiter slows down repeated failures for a key (an account, an address):
// after Free failures, each new failure blocks the key for a delay that
// doubles, from Base up to Max. A key is forgotten Window after its last
// failure. It lives in memory: each instance counts on its own.
type Limiter struct {
	Free   int
	Base   time.Duration
	Max    time.Duration
	Window time.Duration

	mu      sync.Mutex
	entries map[string]*limitEntry
	ops     int
	now     func() time.Time
}

type limitEntry struct {
	failures int
	last     time.Time
	blocked  time.Time
}

// maxLimitEntries bounds the memory a flood of distinct keys can take.
const maxLimitEntries = 100_000

// NewLimiter returns a limiter.
func NewLimiter(free int, base, max, window time.Duration) *Limiter {
	return &Limiter{Free: free, Base: base, Max: max, Window: window, entries: map[string]*limitEntry{}, now: time.Now}
}

// Wait returns how long key is still blocked; 0 means it may try.
func (l *Limiter) Wait(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entry(key, false)
	if e == nil {
		return 0
	}
	return max(e.blocked.Sub(l.now()), 0)
}

// Fail records a failure for key.
func (l *Limiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entry(key, true)
	if e == nil {
		return
	}
	now := l.now()
	e.failures++
	e.last = now
	if over := e.failures - l.Free; over > 0 {
		d := l.Base
		for i := 1; i < over && d < l.Max; i++ {
			d *= 2
		}
		e.blocked = now.Add(min(d, l.Max))
	}
}

// Reset forgets key, after a success.
func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// entry returns the live entry of key, creating it if asked. The caller
// holds l.mu.
func (l *Limiter) entry(key string, create bool) *limitEntry {
	now := l.now()
	l.ops++
	if l.ops%1024 == 0 || len(l.entries) >= maxLimitEntries {
		for k, e := range l.entries {
			if l.expired(e, now) {
				delete(l.entries, k)
			}
		}
	}
	e := l.entries[key]
	if e != nil && l.expired(e, now) {
		delete(l.entries, key)
		e = nil
	}
	if e == nil && create && len(l.entries) < maxLimitEntries {
		e = &limitEntry{}
		l.entries[key] = e
	}
	return e
}

func (l *Limiter) expired(e *limitEntry, now time.Time) bool {
	return now.Sub(e.last) > l.Window && !now.Before(e.blocked)
}

// AddrKey is the limiter key of a client address: the address for IPv4,
// its /64 for IPv6 (one subscriber usually holds a whole /64).
func AddrKey(a netip.Addr) string {
	if !a.IsValid() {
		return "addr:unknown"
	}
	a = a.Unmap()
	if a.Is6() {
		p, _ := a.Prefix(64)
		return "addr:" + p.String()
	}
	return "addr:" + a.String()
}
