package sse

import (
	"slices"
	"testing"
	"time"
)

func TestCursor(t *testing.T) {
	now := time.Unix(1000, 0)
	c := newCursor(0)
	if got := c.add([]int64{1, 2, 3}, now); !slices.Equal(got, []bool{true, true, true}) || c.low != 3 {
		t.Fatalf("in order: %v, low %d", got, c.low)
	}
	// 5 commits before 4: 4 is waited for.
	if got := c.add([]int64{5}, now); !slices.Equal(got, []bool{true}) || c.low != 3 {
		t.Fatalf("gap: %v, low %d", got, c.low)
	}
	if got := c.add([]int64{4, 5}, now.Add(time.Second)); !slices.Equal(got, []bool{true, false}) || c.low != 5 {
		t.Fatalf("gap filled: %v, low %d", got, c.low)
	}
	// 7 never comes (a rollback): skipped once gapWait has passed.
	c.add([]int64{6, 8}, now)
	if c.low != 6 {
		t.Fatalf("low %d", c.low)
	}
	if got := c.add([]int64{8}, now.Add(gapWait-time.Second)); !slices.Equal(got, []bool{false}) || c.low != 6 {
		t.Fatalf("still waiting: %v, low %d", got, c.low)
	}
	if got := c.add(nil, now.Add(gapWait+time.Second)); len(got) != 0 || c.low != 8 || len(c.seen) != 0 || len(c.gaps) != 0 {
		t.Fatalf("gap given up: low %d, seen %v, gaps %v", c.low, c.seen, c.gaps)
	}
	// An id at or below low was delivered or given up.
	if got := c.add([]int64{7}, now); !slices.Equal(got, []bool{false}) {
		t.Errorf("late id below low: %v", got)
	}
}
