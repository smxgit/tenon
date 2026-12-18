package jobs

import "time"

// backoff returns the delay before the attempt after attempt (1 for the
// first failure): base × 2^(attempt-1), at most max, then ±10% from rnd,
// a number in [0, 1].
func backoff(attempt int, base, max time.Duration, rnd func() float64) time.Duration {
	d := base
	for i := 1; i < attempt && d < max; i++ {
		d *= 2
	}
	d = min(d, max)
	return time.Duration(float64(d) * (0.9 + 0.2*rnd()))
}
