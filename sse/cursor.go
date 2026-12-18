package sse

import (
	"maps"
	"slices"
	"time"
)

// gapWait is how long the relay waits for an id below the highest it has
// read: a transaction that took its id first and commits later. An id
// still missing after it, often a rolled back insert, is given up.
const gapWait = 30 * time.Second

// maxGapSpan bounds the ids a cursor waits for, so that a jump in the
// sequence does not make it track millions of them.
const maxGapSpan = 10000

// cursor follows the ids of tenon_events read by one instance. Every id
// up to low is done; above it, seen are the ids delivered and gaps the
// missing ones, by the time they were first missed.
type cursor struct {
	low, max int64
	seen     map[int64]bool
	gaps     map[int64]time.Time
	unknown  bool // started on an empty table: the sequence is unknown
}

// unknownSpan is how many ids below the first it reads a cursor started
// on an empty table waits for.
const unknownSpan = 100

// newCursor returns a cursor past low, the highest id of the table; 0 for
// an empty table, whose sequence may be anywhere: it then waits for the
// unknownSpan ids below the first it reads.
func newCursor(low int64) *cursor {
	return &cursor{low: low, max: low, seen: map[int64]bool{}, gaps: map[int64]time.Time{}, unknown: low == 0}
}

// gapIDs returns the ids the cursor waits for, in order.
func (c *cursor) gapIDs() []int64 {
	return slices.Sorted(maps.Keys(c.gaps))
}

// add records ids, read in ascending order with id > c.low, and reports
// which of them are new.
func (c *cursor) add(ids []int64, now time.Time) []bool {
	if c.unknown && len(ids) > 0 {
		start := max(0, ids[0]-1-unknownSpan) // transactions still open may hold the ids below
		c.low, c.max, c.unknown = start, start, false
	}
	fresh := make([]bool, len(ids))
	for i, id := range ids {
		if id <= c.low || c.seen[id] {
			continue
		}
		c.seen[id], fresh[i] = true, true
		delete(c.gaps, id)
		c.max = max(c.max, id)
	}
	if c.max-c.low > maxGapSpan {
		c.drop(c.max - maxGapSpan)
	}
	for id := c.low + 1; id < c.max; id++ {
		if _, ok := c.gaps[id]; !ok && !c.seen[id] {
			c.gaps[id] = now
		}
	}
	for c.low < c.max {
		n := c.low + 1
		if since, ok := c.gaps[n]; ok && now.Sub(since) <= gapWait {
			break
		}
		c.drop(n)
	}
	return fresh
}

// drop moves low up to n, forgetting what is below.
func (c *cursor) drop(n int64) {
	if n-c.low > int64(len(c.seen)+len(c.gaps)) { // a jump: walk the maps
		maps.DeleteFunc(c.seen, func(id int64, _ bool) bool { return id <= n })
		maps.DeleteFunc(c.gaps, func(id int64, _ time.Time) bool { return id <= n })
	} else {
		for id := c.low + 1; id <= n; id++ {
			delete(c.seen, id)
			delete(c.gaps, id)
		}
	}
	c.low = n
}
