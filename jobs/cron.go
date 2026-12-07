package jobs

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// spec is a parsed schedule: five cron fields as bit sets, or an @every
// interval.
type spec struct {
	minute, hour, dom, month, dow uint64
	// domAll and dowAll record a "*" day field: when both day fields are
	// restricted, a day matches either (cron's rule).
	domAll, dowAll bool
	every          time.Duration
}

var macros = map[string]string{
	"@hourly":  "0 * * * *",
	"@daily":   "0 0 * * *",
	"@weekly":  "0 0 * * 0",
	"@monthly": "0 0 1 * *",
}

var monthNames = []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
var dayNames = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

// maxSearch bounds the minutes, hours, days and months next and prev
// step through: far above what any valid spec needs within five years.
const maxSearch = 600_000

// probeFrom is where parseSpec checks that a spec fires.
var probeFrom = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// parseSpec parses a 5-field cron spec (minute, hour, day of month, month,
// day of week), one of @hourly, @daily, @weekly, @monthly, or
// "@every <duration>" of at least a minute.
func parseSpec(s string) (spec, error) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "@every "); ok {
		d, err := time.ParseDuration(strings.TrimSpace(rest))
		if err != nil || d < time.Minute {
			return spec{}, fmt.Errorf("jobs: spec %q: @every takes a duration of at least 1m", s)
		}
		return spec{every: d}, nil
	}
	if strings.HasPrefix(s, "@") {
		m, ok := macros[s]
		if !ok {
			return spec{}, fmt.Errorf("jobs: spec %q: %s is not @hourly, @daily, @weekly, @monthly or @every", s, s)
		}
		s = m
	}
	f := strings.Fields(s)
	if len(f) != 5 {
		return spec{}, fmt.Errorf("jobs: spec %q: want 5 fields: minute hour day-of-month month day-of-week", s)
	}
	var sp spec
	var err error
	fields := []struct {
		name     string
		dst      *uint64
		lo, hi   int
		names    []string
		namesLo  int
		allField *bool
	}{
		{"minute", &sp.minute, 0, 59, nil, 0, nil},
		{"hour", &sp.hour, 0, 23, nil, 0, nil},
		{"day of month", &sp.dom, 1, 31, nil, 0, &sp.domAll},
		{"month", &sp.month, 1, 12, monthNames, 1, nil},
		{"day of week", &sp.dow, 0, 7, dayNames, 0, &sp.dowAll},
	}
	for i, fd := range fields {
		*fd.dst, err = parseField(f[i], fd.lo, fd.hi, fd.names, fd.namesLo)
		if err != nil {
			return spec{}, fmt.Errorf("jobs: spec %q: %s: %w", s, fd.name, err)
		}
		if fd.allField != nil {
			*fd.allField = f[i] == "*"
		}
	}
	if sp.dow&(1<<7) != 0 { // 7 is Sunday too
		sp.dow = sp.dow&^(1<<7) | 1
	}
	if n := sp.next(probeFrom, time.UTC); n.IsZero() {
		return spec{}, fmt.Errorf("jobs: spec %q never fires", s)
	}
	return sp, nil
}

// parseField parses a comma-separated list of *, n, a-b, with an optional
// /step, into a bit set.
func parseField(s string, lo, hi int, names []string, namesLo int) (uint64, error) {
	var set uint64
	for part := range strings.SplitSeq(s, ",") {
		rng, stepText, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepText)
			if err != nil || n < 1 || n > hi {
				return 0, fmt.Errorf("bad step %q", stepText)
			}
			step = n
		}
		a, b := lo, hi
		switch {
		case rng == "*":
		default:
			from, to, isRange := strings.Cut(rng, "-")
			var err error
			if a, err = fieldValue(from, lo, hi, names, namesLo); err != nil {
				return 0, err
			}
			b = a
			if isRange {
				if b, err = fieldValue(to, lo, hi, names, namesLo); err != nil {
					return 0, err
				}
				if b < a {
					return 0, fmt.Errorf("range %q ends before it starts", rng)
				}
			} else if hasStep {
				b = hi
			}
		}
		for v := a; v <= b; v += step {
			set |= 1 << v
		}
	}
	return set, nil
}

func fieldValue(s string, lo, hi int, names []string, namesLo int) (int, error) {
	if i := indexOf(names, strings.ToLower(s)); i >= 0 {
		return i + namesLo, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not a number", s)
	}
	if n < lo || n > hi {
		return 0, fmt.Errorf("%d is out of range %d-%d", n, lo, hi)
	}
	return n, nil
}

func indexOf(list []string, s string) int {
	for i, v := range list {
		if v == s {
			return i
		}
	}
	return -1
}

func has(set uint64, v int) bool { return set&(1<<v) != 0 }

// dayMatches applies cron's rule: with both day fields restricted, a day
// matches either.
func (sp spec) dayMatches(c time.Time) bool {
	d, w := has(sp.dom, c.Day()), has(sp.dow, int(c.Weekday()))
	if sp.domAll || sp.dowAll {
		return d && w
	}
	return d || w
}

// instant returns the first instant at which the wall clock of loc shows
// civil (a UTC time standing for a date and time of day), and false when
// that wall time does not exist (a daylight saving gap).
func instant(civil time.Time, loc *time.Location) (time.Time, bool) {
	t := time.Date(civil.Year(), civil.Month(), civil.Day(), civil.Hour(), civil.Minute(), 0, 0, loc)
	same := func(u time.Time) bool {
		l := u.In(loc)
		return l.Year() == civil.Year() && l.YearDay() == civil.YearDay() && l.Hour() == civil.Hour() && l.Minute() == civil.Minute()
	}
	if !same(t) {
		return time.Time{}, false
	}
	for _, back := range []time.Duration{2 * time.Hour, time.Hour, 30 * time.Minute} {
		if u := t.Add(-back); same(u) {
			return u.UTC(), true
		}
	}
	return t.UTC(), true
}

// civilOf returns the wall time of t in loc as a UTC time, for calendar
// arithmetic free of offsets.
func civilOf(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), 0, 0, time.UTC)
}

// next returns the first slot strictly after after, as a UTC instant, or
// the zero time when there is none within the search bound.
func (sp spec) next(after time.Time, loc *time.Location) time.Time {
	if sp.every > 0 {
		return sp.floor(after).Add(sp.every)
	}
	c := civilOf(after, loc).Add(time.Minute)
	for range maxSearch {
		switch {
		case !has(sp.month, int(c.Month())):
			c = time.Date(c.Year(), c.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		case !sp.dayMatches(c):
			c = time.Date(c.Year(), c.Month(), c.Day()+1, 0, 0, 0, 0, time.UTC)
		case !has(sp.hour, c.Hour()):
			c = time.Date(c.Year(), c.Month(), c.Day(), c.Hour()+1, 0, 0, 0, time.UTC)
		case !has(sp.minute, c.Minute()):
			c = c.Add(time.Minute)
		default:
			if t, ok := instant(c, loc); ok && t.After(after) {
				return t
			}
			c = c.Add(time.Minute)
		}
	}
	return time.Time{}
}

// prev returns the latest slot at or before at, as a UTC instant, or the
// zero time when there is none within the search bound.
func (sp spec) prev(at time.Time, loc *time.Location) time.Time {
	if sp.every > 0 {
		return sp.floor(at)
	}
	c := civilOf(at, loc)
	for range maxSearch {
		switch {
		case !has(sp.month, int(c.Month())):
			c = time.Date(c.Year(), c.Month(), 1, 0, 0, 0, 0, time.UTC).Add(-time.Minute)
		case !sp.dayMatches(c):
			c = time.Date(c.Year(), c.Month(), c.Day(), 0, 0, 0, 0, time.UTC).Add(-time.Minute)
		case !has(sp.hour, c.Hour()):
			c = time.Date(c.Year(), c.Month(), c.Day(), c.Hour(), 0, 0, 0, time.UTC).Add(-time.Minute)
		case !has(sp.minute, c.Minute()):
			c = c.Add(-time.Minute)
		default:
			if t, ok := instant(c, loc); ok && !t.After(at) {
				return t
			}
			c = c.Add(-time.Minute)
		}
	}
	return time.Time{}
}

// floor returns the last multiple of every since the Unix epoch at or
// before t.
func (sp spec) floor(t time.Time) time.Time {
	ms, step := t.UnixMilli(), sp.every.Milliseconds()
	n := ms / step
	if ms < 0 && ms%step != 0 {
		n--
	}
	return time.UnixMilli(n * step).UTC()
}
