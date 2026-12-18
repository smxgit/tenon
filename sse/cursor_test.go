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

// While a gap is open, the poller reads new rows above max and the
// missing ids alone, not every row above low again.
func TestCursorGapIDs(t *testing.T) {
	now := time.Unix(1000, 0)
	c := newCursor(10)
	c.add([]int64{11, 13, 16}, now)
	if c.low != 11 || c.max != 16 || !slices.Equal(c.gapIDs(), []int64{12, 14, 15}) {
		t.Errorf("low %d, max %d, gaps %v", c.low, c.max, c.gapIDs())
	}
}

// A cursor started on an empty table does not know the sequence: it waits
// for the unknownSpan ids below the first it reads, not for every id.
func TestCursorEmptyStart(t *testing.T) {
	c := newCursor(0)
	c.add([]int64{5_000_000, 5_000_002}, time.Unix(1000, 0))
	gaps := c.gapIDs()
	if c.low != 5_000_000-1-unknownSpan || len(gaps) != unknownSpan+1 || gaps[0] != c.low+1 || gaps[len(gaps)-1] != 5_000_001 {
		t.Errorf("low %d, %d gaps", c.low, len(gaps))
	}
}

// A jump in the sequence is handled without walking every id.
func TestCursorJump(t *testing.T) {
	c := newCursor(1)
	start := time.Now()
	c.add([]int64{1_000_000_000}, time.Unix(1000, 0))
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("a jump of 1e9 took %v", d)
	}
	if len(c.gaps) > maxGapSpan || c.low < 1_000_000_000-maxGapSpan {
		t.Errorf("low %d, %d gaps", c.low, len(c.gaps))
	}
}
