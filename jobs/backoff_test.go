package jobs

import (
	"testing"
	"time"
)

func TestBackoff(t *testing.T) {
	half := func() float64 { return 0.5 }
	base, max := 15*time.Second, 6*time.Hour
	for _, c := range []struct {
		attempt int
		want    time.Duration
	}{{1, 15 * time.Second}, {2, 30 * time.Second}, {3, 60 * time.Second}, {20, 6 * time.Hour}, {200, 6 * time.Hour}} {
		if got := backoff(c.attempt, base, max, half); got != c.want {
			t.Errorf("attempt %d: %v, want %v", c.attempt, got, c.want)
		}
	}
	lo, hi := backoff(3, base, max, func() float64 { return 0 }), backoff(3, base, max, func() float64 { return 1 })
	if lo != 54*time.Second || hi != 66*time.Second {
		t.Errorf("jitter: %v and %v, want 54s and 66s", lo, hi)
	}
}
