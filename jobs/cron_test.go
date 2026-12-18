package jobs

import (
	"strings"
	"testing"
	"time"
)

func TestParseSpec(t *testing.T) {
	for _, ok := range []string{"*/15 * * * *", "0 3 * * mon-fri", "0 0 1,15 * *", "@daily", "@hourly", "@weekly", "@monthly",
		"@every 5m", "0 12 * jan,jul sun", "0 0 * * 7", "5-55/10 1-5 * * *", "0 0 29 2 *"} {
		if _, err := parseSpec(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, c := range []struct{ spec, field string }{
		{"61 * * * *", "minute"},
		{"* 24 * * *", "hour"},
		{"* * 0 * *", "day of month"},
		{"* * * 13 *", "month"},
		{"* * * * 8", "day of week"},
		{"* * *", "5 fields"},
		{"@every 30s", "@every"},
		{"@every -1m", "@every"},
		{"@yearly", "@yearly"},
		{"0 0 30 2 *", "never"},
		{"", "5 fields"},
		{"*/0 * * * *", "minute"},
		{"5-1 * * * *", "minute"},
		{"x * * * *", "minute"},
	} {
		_, err := parseSpec(c.spec)
		if err == nil || !strings.Contains(err.Error(), c.field) {
			t.Errorf("%q: err %v, want one naming %q", c.spec, err, c.field)
		}
	}
}

func mustSpec(t *testing.T, s string) spec {
	t.Helper()
	sp, err := parseSpec(s)
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestNext(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Skip("no tz data:", err)
	}
	for _, c := range []struct {
		spec        string
		loc         *time.Location
		after, want string
	}{
		{"0 0 31 * *", time.UTC, "2027-01-31T00:00:00Z", "2027-03-31T00:00:00Z"},
		{"0 0 29 2 *", time.UTC, "2027-03-01T00:00:00Z", "2028-02-29T00:00:00Z"},
		{"*/15 * * * *", time.UTC, "2027-01-01T10:07:30Z", "2027-01-01T10:15:00Z"},
		{"*/15 * * * *", time.UTC, "2027-01-01T10:15:00Z", "2027-01-01T10:30:00Z"},
		// DST gap: 02:30 does not exist on 2027-03-28 in Paris.
		{"30 2 * * *", paris, "2027-03-27T12:00:00Z", "2027-03-29T00:30:00Z"},
		// DST repeat: 02:30 exists twice on 2027-10-31; only the first runs.
		{"30 2 * * *", paris, "2027-10-30T12:00:00Z", "2027-10-31T00:30:00Z"},
		{"30 2 * * *", paris, "2027-10-31T00:30:00Z", "2027-11-01T01:30:00Z"},
		{"@every 5m", time.UTC, "2027-01-01T10:07:00Z", "2027-01-01T10:10:00Z"},
		// Day of month and day of week both restricted: either matches.
		// 2027-01-13 is a Wednesday, 2027-01-15 a Friday.
		{"0 0 13 * fri", time.UTC, "2027-01-12T00:00:00Z", "2027-01-13T00:00:00Z"},
		{"0 0 13 * fri", time.UTC, "2027-01-13T00:00:00Z", "2027-01-15T00:00:00Z"},
		{"0 9 * * mon-fri", time.UTC, "2027-01-15T09:00:00Z", "2027-01-18T09:00:00Z"},
		{"@monthly", time.UTC, "2027-12-15T00:00:00Z", "2028-01-01T00:00:00Z"},
	} {
		got := mustSpec(t, c.spec).next(utc(c.after), c.loc)
		if !got.Equal(utc(c.want)) || got.Location() != time.UTC {
			t.Errorf("%q in %v after %s = %v, want %s", c.spec, c.loc, c.after, got, c.want)
		}
	}
}

func TestPrev(t *testing.T) {
	for _, c := range []struct{ spec, at, want string }{
		{"0 0 31 * *", "2027-03-30T00:00:00Z", "2027-01-31T00:00:00Z"},
		{"*/15 * * * *", "2027-01-01T10:15:00Z", "2027-01-01T10:15:00Z"},
		{"*/15 * * * *", "2027-01-01T10:14:59Z", "2027-01-01T10:00:00Z"},
		{"@every 5m", "2027-01-01T10:07:00Z", "2027-01-01T10:05:00Z"},
	} {
		got := mustSpec(t, c.spec).prev(utc(c.at), time.UTC)
		if !got.Equal(utc(c.want)) {
			t.Errorf("%q at %s = %v, want %s", c.spec, c.at, got, c.want)
		}
	}
}

func FuzzParseSpec(f *testing.F) {
	for _, s := range []string{"*/15 * * * *", "0 3 * * mon-fri", "@every 5m", "0 0 29 2 *", "1-5/2 * 1,2 jan-mar sun"} {
		f.Add(s)
	}
	from := utc("2027-06-15T12:34:00Z")
	f.Fuzz(func(t *testing.T, s string) {
		sp, err := parseSpec(s)
		if err != nil {
			return
		}
		n := sp.next(from, time.UTC)
		if !n.After(from) || n.Sub(from) > 5*366*24*time.Hour {
			t.Fatalf("%q: next = %v", s, n)
		}
		if p := sp.prev(n, time.UTC); !p.Equal(n) {
			t.Fatalf("%q: prev(next) = %v, want %v", s, p, n)
		}
	})
}
