// Package cache is a typed in-memory cache with expiry, a bound on its
// size and a single load per key.
//
// A cache belongs to one instance of the application: several instances
// each keep their own, and a change made on one is not seen by the
// others before the entry expires. Keep the TTL as short as the data
// allows to be stale.
package cache

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Options sets the expiry and the size of a [Cache].
type Options struct {
	// TTL is how long an entry is kept after it was stored; 0 keeps it
	// until it is evicted.
	TTL time.Duration
	// MaxEntries bounds the number of entries: above it, the entry used
	// least recently is evicted. It must be at least 1.
	MaxEntries int
}

// Cache maps keys to values. Its methods are safe for concurrent use.
type Cache[K comparable, V any] struct {
	opts     Options
	mu       sync.Mutex
	entries  map[K]*list.Element // of *entry[K, V]
	lru      list.List           // front: used most recently
	age      list.List           // of *list.Element in lru; front: stored first, so expires first
	inflight map[K]*call[V]
}

type entry[K comparable, V any] struct {
	key     K
	value   V
	expires time.Time // zero: never
	ageEl   *list.Element
}

// call is a load in progress, shared by the callers of one key.
type call[V any] struct {
	done     chan struct{}
	cancel   context.CancelFunc
	waiters  int // callers still waiting, under the cache's lock
	v        V
	err      error
	panicked bool
	panicVal any
	stale    bool // the key changed during the load: do not store
}

// ErrLoadPanicked is returned by [Cache.Get] to the callers of a load
// that panicked, except the one that started it, which gets the panic.
var ErrLoadPanicked = errors.New("cache: the load panicked")

// New returns an empty cache. It panics when MaxEntries is below 1 or TTL
// is negative.
func New[K comparable, V any](opts Options) *Cache[K, V] {
	if opts.MaxEntries < 1 || opts.TTL < 0 {
		panic(fmt.Sprintf("cache: MaxEntries %d must be at least 1 and TTL %v not negative", opts.MaxEntries, opts.TTL))
	}
	return &Cache[K, V]{opts: opts, entries: map[K]*list.Element{}, inflight: map[K]*call[V]{}}
}

// Get returns the value of key. On a miss it calls load and stores what
// it returns; concurrent misses on one key share one call. An error is
// returned to every caller of that call and not stored.
//
// Each caller waits until the load ends or its own ctx ends, whichever
// comes first. The load runs with ctx's values and is cancelled once no
// caller waits for it any more. A load must not call Get for its own key.
func (c *Cache[K, V]) Get(ctx context.Context, key K, load func(context.Context) (V, error)) (V, error) {
	c.mu.Lock()
	if v, ok := c.lookup(key); ok {
		c.mu.Unlock()
		return v, nil
	}
	cl, joined := c.inflight[key]
	if !joined {
		lctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		cl = &call[V]{done: make(chan struct{}), cancel: cancel}
		c.inflight[key] = cl
		go c.run(lctx, key, cl, load)
	}
	cl.waiters++
	c.mu.Unlock()

	select {
	case <-cl.done:
		if cl.panicked && !joined {
			panic(cl.panicVal)
		}
		return cl.v, cl.err
	case <-ctx.Done():
		c.mu.Lock()
		if cl.waiters--; cl.waiters == 0 {
			cl.cancel()
			if c.inflight[key] == cl {
				delete(c.inflight, key) // the next Get starts afresh
			}
		}
		c.mu.Unlock()
		var zero V
		return zero, ctx.Err()
	}
}

// run calls load and publishes its result to the callers of cl.
func (c *Cache[K, V]) run(ctx context.Context, key K, cl *call[V], load func(context.Context) (V, error)) {
	defer func() {
		if r := recover(); r != nil {
			cl.panicked, cl.panicVal, cl.err = true, r, ErrLoadPanicked
		}
		c.mu.Lock()
		if c.inflight[key] == cl {
			delete(c.inflight, key)
		}
		if cl.err == nil && !cl.stale {
			c.store(key, cl.v)
		}
		c.mu.Unlock()
		cl.cancel()
		close(cl.done)
	}()
	cl.v, cl.err = load(ctx)
}

// Set stores v under key, replacing the value a load in progress would
// store.
func (c *Cache[K, V]) Set(key K, v V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forget(key)
	c.store(key, v)
}

// Delete removes key; a load of key in progress does not store its value.
func (c *Cache[K, V]) Delete(key K) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.forget(key)
	if el, ok := c.entries[key]; ok {
		c.remove(el)
	}
}

// Clear removes every entry; the loads in progress do not store their
// values.
func (c *Cache[K, V]) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key := range c.inflight {
		c.forget(key)
	}
	clear(c.entries)
	c.lru.Init()
	c.age.Init()
}

// Len returns the number of entries, expired ones not yet dropped
// included.
func (c *Cache[K, V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// lookup returns the live value of key and marks it used; an expired
// entry is dropped.
func (c *Cache[K, V]) lookup(key K) (V, bool) {
	el, ok := c.entries[key]
	if !ok {
		var zero V
		return zero, false
	}
	e := el.Value.(*entry[K, V])
	if c.expired(e, time.Now()) {
		c.remove(el)
		var zero V
		return zero, false
	}
	c.lru.MoveToFront(el)
	return e.value, true
}

// forget makes the load of key in progress, if any, not store its value.
func (c *Cache[K, V]) forget(key K) {
	if cl, ok := c.inflight[key]; ok {
		cl.stale = true
		delete(c.inflight, key)
	}
}

func (c *Cache[K, V]) store(key K, v V) {
	var expires time.Time
	now := time.Now()
	if c.opts.TTL > 0 {
		expires = now.Add(c.opts.TTL)
	}
	if el, ok := c.entries[key]; ok {
		e := el.Value.(*entry[K, V])
		e.value, e.expires = v, expires
		c.lru.MoveToFront(el)
		c.age.MoveToBack(e.ageEl)
		return
	}
	if len(c.entries) >= c.opts.MaxEntries {
		c.sweep(now)
	}
	for len(c.entries) >= c.opts.MaxEntries {
		c.remove(c.lru.Back())
	}
	el := c.lru.PushFront(&entry[K, V]{key: key, value: v, expires: expires})
	el.Value.(*entry[K, V]).ageEl = c.age.PushBack(el)
	c.entries[key] = el
}

// sweep drops the expired entries: as every entry has the same TTL, they
// are the first ones stored.
func (c *Cache[K, V]) sweep(now time.Time) {
	for a := c.age.Front(); a != nil; a = c.age.Front() {
		el := a.Value.(*list.Element)
		if !c.expired(el.Value.(*entry[K, V]), now) {
			return
		}
		c.remove(el)
	}
}

func (c *Cache[K, V]) expired(e *entry[K, V], now time.Time) bool {
	return !e.expires.IsZero() && !now.Before(e.expires)
}

func (c *Cache[K, V]) remove(el *list.Element) {
	e := el.Value.(*entry[K, V])
	delete(c.entries, e.key)
	c.age.Remove(e.ageEl)
	c.lru.Remove(el)
}
