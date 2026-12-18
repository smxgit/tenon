// Package jobstest is the database suite of package jobs: each database
// starter runs it on its own database.
package jobstest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/internal/jobschema"
	"github.com/smxgit/tenon/jobs"
	"github.com/smxgit/tenon/observe"
)

// Run runs the suite on db. Each test creates the jobs tables and drops
// them when it ends.
func Run(t *testing.T, db *data.DB) {
	for _, c := range []struct {
		name string
		fn   func(*testing.T, *data.DB)
	}{
		{"EnqueueRow", testEnqueueRow},
		{"EnqueueTx", testEnqueueTx},
		{"Unique", testUnique},
		{"Check", testCheck},
		{"Ops", testOps},
		{"RunDone", testRunDone},
		{"Drain", testDrain},
		{"Retry", testRetry},
		{"Panic", testPanic},
		{"BadArgs", testBadArgs},
		{"ExpiredLock", testExpiredLock},
		{"StopMidJob", testStopMidJob},
		{"TwoQueues", testTwoQueues},
		{"Info", testInfo},
		{"Retention", testRetention},
		{"ScheduleFirstStart", testScheduleFirstStart},
		{"ScheduleTick", testScheduleTick},
		{"ScheduleTwoInstances", testScheduleTwoInstances},
		{"ScheduleCatchUp", testScheduleCatchUp},
		{"RunSchedule", testRunSchedule},
		{"UnlistedQueue", testUnlistedQueue},
		{"ExpiredLastAttempt", testExpiredLastAttempt},
		{"StaleOutcome", testStaleOutcome},
		{"LongUniqueKey", testLongUniqueKey},
		{"DeleteFinished", testDeleteFinished},
		{"OnChange", testOnChange},
		{"OnChangeAfterCommit", testOnChangeAfterCommit},
	} {
		t.Run(c.name, func(t *testing.T) {
			up(t, db)
			c.fn(t, db)
		})
	}
}

func exec(t *testing.T, db *data.DB, stmts []string) {
	t.Helper()
	for _, s := range stmts {
		//tenon:allow sql-concat constant schema statements of jobschema
		if _, err := db.Exec(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// up creates the tables and drops them when the test ends.
func up(t *testing.T, db *data.DB) {
	t.Helper()
	exec(t, db, jobschema.Statements(db.Dialect().Name(), false)) // left over by a failed run
	exec(t, db, jobschema.Statements(db.Dialect().Name(), true))
	t.Cleanup(func() { exec(t, db, jobschema.Statements(db.Dialect().Name(), false)) })
}

// Args are the arguments of the suite's jobs.
type Args struct {
	N    int
	Note string
}

// newQueue returns a queue on db with the config c changes.
func newQueue(t *testing.T, db *data.DB, change func(*jobs.Config)) *jobs.Queue {
	t.Helper()
	c := jobs.DefaultConfig()
	if change != nil {
		change(&c)
	}
	q, err := jobs.NewQueue(db, c, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func noop(context.Context, Args) error { return nil }

func count(t *testing.T, db *data.DB, where string, a ...any) int {
	t.Helper()
	var n int
	//tenon:allow sql-concat the test's constant WHERE clause, values are placeholders
	if err := db.QueryRow(t.Context(), "SELECT COUNT(*) FROM tenon_jobs WHERE "+where, a...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func near(got, want time.Time, slack time.Duration) bool {
	d := got.Sub(want)
	return d > -slack && d < slack
}

func testEnqueueRow(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	j := jobs.Define(q, "row", noop)
	ctx := t.Context()
	if err := j.Enqueue(ctx, Args{N: 7, Note: "é<"}); err != nil {
		t.Fatal(err)
	}
	if err := j.Enqueue(ctx, Args{N: 8}, jobs.In(time.Hour)); err != nil {
		t.Fatal(err)
	}
	list, err := q.List(ctx, jobs.Filter{})
	if err != nil || len(list) != 2 {
		t.Fatalf("List = %v, %v", list, err)
	}
	later, now := list[0], list[1] // newest first
	if now.State != jobs.Queued || now.Attempt != 0 || now.Name != "row" || now.Queue != "default" || now.MaxAttempts != 10 {
		t.Errorf("row %+v", now)
	}
	if string(now.Args) != `{"N":7,"Note":"é<"}` && !strings.Contains(string(now.Args), `"N":7`) {
		t.Errorf("args %s", now.Args)
	}
	if !near(now.RunAt, time.Now(), 5*time.Second) || !near(later.RunAt, time.Now().Add(time.Hour), 5*time.Second) {
		t.Errorf("run at %v and %v", now.RunAt, later.RunAt)
	}
}

var errAbort = errors.New("jobstest: abort")

func testEnqueueTx(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	j := jobs.Define(q, "tx", noop)
	ctx := t.Context()
	err := db.Tx(ctx, func(ctx context.Context) error {
		if err := j.Enqueue(ctx, Args{N: 1}); err != nil {
			return err
		}
		return errAbort
	})
	if !errors.Is(err, errAbort) || count(t, db, "name = ?", "tx") != 0 {
		t.Fatalf("rolled back: %v, %d rows", err, count(t, db, "name = ?", "tx"))
	}
	if err := db.Tx(ctx, func(ctx context.Context) error { return j.Enqueue(ctx, Args{N: 2}) }); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "name = ?", "tx"); n != 1 {
		t.Errorf("committed: %d rows", n)
	}
}

func testUnique(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	j := jobs.Define(q, "uniq", noop)
	ctx := t.Context()
	if err := j.Enqueue(ctx, Args{N: 1}, jobs.Unique("user:1")); err != nil {
		t.Fatal(err)
	}
	// Inside a transaction too, a duplicate leaves the transaction usable.
	err := db.Tx(ctx, func(ctx context.Context) error {
		if err := j.Enqueue(ctx, Args{N: 2}, jobs.Unique("user:1")); !errors.Is(err, jobs.ErrDuplicate) {
			t.Errorf("duplicate in tx: %v", err)
		}
		return j.Enqueue(ctx, Args{N: 3}, jobs.Unique("user:2"))
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "name = ?", "uniq"); n != 2 {
		t.Errorf("%d rows, want 2", n)
	}
	// Once the job ends, the key is free again.
	list, _ := q.List(ctx, jobs.Filter{})
	for _, it := range list {
		if strings.Contains(string(it.Args), `"N":1`) {
			if err := q.CancelJob(ctx, it.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := j.Enqueue(ctx, Args{N: 4}, jobs.Unique("user:1")); err != nil {
		t.Errorf("key not freed: %v", err)
	}
}

func testCheck(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	if err := q.Check(t.Context()); err != nil {
		t.Fatalf("after up: %v", err)
	}
	exec(t, db, jobschema.Statements(db.Dialect().Name(), false))
	err := q.Check(t.Context())
	if err == nil || !strings.Contains(err.Error(), "tenon_jobs is missing") {
		t.Errorf("after down: %v", err)
	}
	exec(t, db, jobschema.Statements(db.Dialect().Name(), true)) // for the cleanup
}

func testOps(t *testing.T, db *data.DB) {
	q := newQueue(t, db, func(c *jobs.Config) { c.Queues = map[string]int{"default": 2, "mail": 1} })
	a := jobs.Define(q, "a", noop)
	b := jobs.Define(q, "b", noop, jobs.OnQueue("mail"), jobs.MaxAttempts(3))
	ctx := t.Context()
	for range 3 {
		if err := a.Enqueue(ctx, Args{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Enqueue(ctx, Args{}); err != nil {
		t.Fatal(err)
	}
	st, err := q.Stats(ctx)
	if err != nil || st["default"][jobs.Queued] != 3 || st["mail"][jobs.Queued] != 1 {
		t.Fatalf("Stats = %v, %v", st, err)
	}
	mail, err := q.List(ctx, jobs.Filter{Queue: "mail"})
	if err != nil || len(mail) != 1 || mail[0].MaxAttempts != 3 {
		t.Fatalf("List mail = %+v, %v", mail, err)
	}
	if err := q.Retry(ctx, mail[0].ID); err == nil {
		t.Error("Retry of a queued job succeeded")
	}
	if err := q.CancelJob(ctx, mail[0].ID); err != nil {
		t.Fatal(err)
	}
	got, err := q.Get(ctx, mail[0].ID)
	if err != nil || got.State != jobs.Cancelled || got.FinishedAt.IsZero() {
		t.Errorf("Get = %+v, %v", got, err)
	}
	if _, err := q.Get(ctx, 1<<40); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("Get unknown: %v", err)
	}
	if err := q.CancelJob(ctx, mail[0].ID); err == nil {
		t.Error("cancelled twice")
	}
}

// start starts q and stops it when the test ends.
func start(t *testing.T, q *jobs.Queue) {
	t.Helper()
	if err := q.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		q.Stop(ctx)
	})
}

// eventually polls cond for up to d.
func eventually(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(d); !cond(); {
		if time.Now().After(end) {
			t.Fatalf("after %v: %s", d, what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func only(t *testing.T, q *jobs.Queue, name string) jobs.JobInfo {
	t.Helper()
	list, err := q.List(t.Context(), jobs.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	var out []jobs.JobInfo
	for _, j := range list {
		if j.Name == name {
			out = append(out, j)
		}
	}
	if len(out) != 1 {
		t.Fatalf("%d jobs %s, want 1: %+v", len(out), name, out)
	}
	return out[0]
}

func testRunDone(t *testing.T, db *data.DB) {
	// An hour between polls: the job runs because Enqueue wakes the queue.
	q := newQueue(t, db, func(c *jobs.Config) { c.Poll = time.Hour })
	ran := make(chan int, 1)
	j := jobs.Define(q, "done", func(_ context.Context, a Args) error { ran <- a.N; return nil })
	start(t, q)
	time.Sleep(50 * time.Millisecond) // the first poll has passed
	if err := db.Tx(t.Context(), func(ctx context.Context) error { return j.Enqueue(ctx, Args{N: 5}, jobs.Unique("k")) }); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-ran:
		if n != 5 {
			t.Errorf("args N = %d", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the job did not run within 2s of its commit")
	}
	eventually(t, 2*time.Second, "job done", func() bool { return only(t, q, "done").State == jobs.Done })
	if n := count(t, db, "unique_key IS NOT NULL"); n != 0 {
		t.Errorf("unique key kept on a done job")
	}
	if got := only(t, q, "done"); got.Attempt != 1 || got.FinishedAt.IsZero() {
		t.Errorf("done job %+v", got)
	}
}

func testDrain(t *testing.T, db *data.DB) {
	q := newQueue(t, db, func(c *jobs.Config) { c.Enabled = false })
	var mu sync.Mutex
	var seen []int
	var j *jobs.Job[Args]
	j = jobs.Define(q, "drain", func(ctx context.Context, a Args) error {
		mu.Lock()
		seen = append(seen, a.N)
		mu.Unlock()
		if a.N == 1 {
			return j.Enqueue(ctx, Args{N: 10})
		}
		return nil
	})
	ctx := t.Context()
	for n := 1; n <= 3; n++ {
		if err := j.Enqueue(ctx, Args{N: n}); err != nil {
			t.Fatal(err)
		}
	}
	if err := j.Enqueue(ctx, Args{N: 99}, jobs.In(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(len(seen)) != "4" || count(t, db, "state = 'done'") != 4 || count(t, db, "state = 'queued'") != 1 {
		t.Errorf("drained %v; %d done, %d queued", seen, count(t, db, "state = 'done'"), count(t, db, "state = 'queued'"))
	}
}

var errBoom = errors.New("boom")

func testRetry(t *testing.T, db *data.DB) {
	q := newQueue(t, db, func(c *jobs.Config) { c.Backoff.Base = 10 * time.Second })
	ctx := t.Context()
	plain := jobs.Define(q, "plain", func(context.Context, Args) error { return errBoom })
	in := jobs.Define(q, "retry-in", func(context.Context, Args) error { return jobs.RetryIn(time.Second, errBoom) })
	cancel := jobs.Define(q, "cancel", func(context.Context, Args) error { return jobs.Cancel(errBoom) })
	two := jobs.Define(q, "two", func(context.Context, Args) error { return jobs.RetryIn(time.Millisecond, errBoom) }, jobs.MaxAttempts(2))
	for _, j := range []*jobs.Job[Args]{plain, in, cancel, two} {
		if err := j.Enqueue(ctx, Args{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := only(t, q, "plain")
	if p.State != jobs.Queued || p.Attempt != 1 || p.LastError != "boom" || !near(p.RunAt, now.Add(10*time.Second), 2*time.Second) {
		t.Errorf("plain after a failure: %+v (now %v)", p, now)
	}
	if r := only(t, q, "retry-in"); r.State != jobs.Queued || !near(r.RunAt, now.Add(time.Second), 900*time.Millisecond) {
		t.Errorf("RetryIn: %+v", r)
	}
	if c := only(t, q, "cancel"); c.State != jobs.Failed || c.Attempt != 1 || c.FinishedAt.IsZero() {
		t.Errorf("Cancel: %+v", c)
	}
	time.Sleep(20 * time.Millisecond)
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if tw := only(t, q, "two"); tw.State != jobs.Failed || tw.Attempt != 2 {
		t.Errorf("after max attempts: %+v", tw)
	}
}

func testPanic(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	j := jobs.Define(q, "panics", func(context.Context, Args) error { panic("kaboom") }, jobs.MaxAttempts(1))
	ok := jobs.Define(q, "after", noop)
	ctx := t.Context()
	j.Enqueue(ctx, Args{})
	ok.Enqueue(ctx, Args{})
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	p := only(t, q, "panics")
	if p.State != jobs.Failed || !strings.Contains(p.LastError, "panic: kaboom") || !strings.Contains(p.LastError, ".go:") {
		t.Errorf("panic: %+v", p)
	}
	if only(t, q, "after").State != jobs.Done {
		t.Error("the queue stopped after a panic")
	}
}

func testBadArgs(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	j := jobs.Define(q, "bad-args", noop)
	ctx := t.Context()
	j.Enqueue(ctx, Args{N: 1})
	if _, err := db.Exec(ctx, `UPDATE tenon_jobs SET args = '{"N":"not a number"}'`); err != nil {
		t.Fatal(err)
	}
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	if b := only(t, q, "bad-args"); b.State != jobs.Failed || b.Attempt != 1 || !strings.Contains(b.LastError, "decode") {
		t.Errorf("bad args: %+v", b)
	}
}

func testExpiredLock(t *testing.T, db *data.DB) {
	q := newQueue(t, db, func(c *jobs.Config) { c.Poll = 20 * time.Millisecond })
	j := jobs.Define(q, "stuck", noop)
	ctx := t.Context()
	j.Enqueue(ctx, Args{})
	past := time.Now().Add(-time.Minute).UnixMilli()
	if _, err := db.Exec(ctx, "UPDATE tenon_jobs SET state = 'running', attempt = 1, locked_until = ?, locked_by = 'dead'", past); err != nil {
		t.Fatal(err)
	}
	start(t, q)
	eventually(t, 3*time.Second, "the stuck job runs", func() bool { return only(t, q, "stuck").State == jobs.Done })
	if a := only(t, q, "stuck").Attempt; a != 2 {
		t.Errorf("attempt %d, want 2", a)
	}
}

func testStopMidJob(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	running := make(chan struct{})
	var cancelled bool
	j := jobs.Define(q, "slow", func(ctx context.Context, _ Args) error {
		close(running)
		<-ctx.Done()
		cancelled = true
		return ctx.Err()
	})
	if err := q.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	j.Enqueue(t.Context(), Args{})
	select {
	case <-running:
	case <-time.After(3 * time.Second):
		t.Fatal("the job did not start")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	q.Stop(ctx)
	s := only(t, q, "slow")
	if !cancelled || s.State != jobs.Queued || s.Attempt != 0 {
		t.Errorf("after Stop: cancelled %v, %+v", cancelled, s)
	}
}

func testTwoQueues(t *testing.T, db *data.DB) {
	const total = 1000
	var mu sync.Mutex
	runs := map[int]int{}
	define := func() (*jobs.Queue, *jobs.Job[Args]) {
		q := newQueue(t, db, func(c *jobs.Config) { c.Queues = map[string]int{"default": 4}; c.Poll = 20 * time.Millisecond })
		return q, jobs.Define(q, "count", func(_ context.Context, a Args) error {
			mu.Lock()
			runs[a.N]++
			mu.Unlock()
			return nil
		})
	}
	q1, j := define()
	q2, _ := define()
	ctx := t.Context()
	if err := db.Tx(ctx, func(ctx context.Context) error {
		for n := range total {
			if err := j.Enqueue(ctx, Args{N: n}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	start(t, q1)
	start(t, q2)
	eventually(t, 60*time.Second, "1000 jobs done", func() bool { return count(t, db, "state = 'done'") == total })
	mu.Lock()
	defer mu.Unlock()
	for n := range total {
		if runs[n] != 1 {
			t.Fatalf("job %d ran %d times", n, runs[n])
		}
	}
}

func testInfo(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	var info jobs.JobInfo
	var deadline time.Duration
	var trace observe.Trace
	j := jobs.Define(q, "info", func(ctx context.Context, _ Args) error {
		info, _ = jobs.Info(ctx)
		d, _ := ctx.Deadline()
		deadline = time.Until(d)
		trace, _ = observe.TraceFrom(ctx)
		return nil
	}, jobs.Timeout(time.Minute))
	tr := observe.Trace{TraceID: "4bf92f3577b34da6a3ce929d0e0e4736", SpanID: "00f067aa0ba902b7", Sampled: true}
	if err := j.Enqueue(observe.WithTrace(t.Context(), tr), Args{}); err != nil {
		t.Fatal(err)
	}
	if err := q.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if info.Name != "info" || info.Attempt != 1 || info.ID == 0 {
		t.Errorf("Info = %+v", info)
	}
	if deadline < 50*time.Second || deadline > time.Minute {
		t.Errorf("deadline in %v, want about 1m", deadline)
	}
	if trace != tr {
		t.Errorf("trace %+v, want %+v", trace, tr)
	}
}

func testRetention(t *testing.T, db *data.DB) {
	q := newQueue(t, db, func(c *jobs.Config) { c.Retention.Done = time.Millisecond; c.Poll = 20 * time.Millisecond })
	done := jobs.Define(q, "old-done", noop)
	fail := jobs.Define(q, "old-failed", func(context.Context, Args) error { return jobs.Cancel(errBoom) })
	ctx := t.Context()
	done.Enqueue(ctx, Args{})
	fail.Enqueue(ctx, Args{})
	if err := q.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	start(t, q)
	eventually(t, 3*time.Second, "the done job deleted", func() bool { return count(t, db, "name = 'old-done'") == 0 })
	if n := count(t, db, "name = 'old-failed'"); n != 1 {
		t.Errorf("a failed job within its retention was deleted")
	}
}

func nothing(context.Context) error { return nil }

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func lastSlot(t *testing.T, db *data.DB, name string) time.Time {
	t.Helper()
	var n int64
	if err := db.QueryRow(t.Context(), "SELECT last_slot FROM tenon_schedules WHERE name = ?", name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return time.UnixMilli(n).UTC()
}

func testScheduleFirstStart(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	jobs.Schedule(q, "nightly", "0 3 * * *", nothing)
	if err := q.Tick(t.Context(), at("2027-01-01T10:02:00Z")); err != nil {
		t.Fatal(err)
	}
	if got := lastSlot(t, db, "nightly"); !got.Equal(at("2027-01-01T03:00:00Z")) {
		t.Errorf("last slot %v, want the current one, 03:00", got)
	}
	if n := count(t, db, "1 = 1"); n != 0 {
		t.Errorf("%d jobs on first start, want 0: the first run is the next slot", n)
	}
}

func testScheduleTick(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	jobs.Schedule(q, "every5", "*/5 * * * *", nothing)
	ctx := t.Context()
	for _, now := range []string{"2027-01-01T10:02:00Z", "2027-01-01T10:06:00Z", "2027-01-01T10:07:00Z"} {
		if err := q.Tick(ctx, at(now)); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(t, db, "unique_key = ?", "schedule:every5:2027-01-01T10:05:00Z"); n != 1 || count(t, db, "1 = 1") != 1 {
		t.Errorf("slot jobs: %d with the slot key, %d in all; want 1 and 1", n, count(t, db, "1 = 1"))
	}
	if got := lastSlot(t, db, "every5"); !got.Equal(at("2027-01-01T10:05:00Z")) {
		t.Errorf("last slot %v", got)
	}
}

func testScheduleTwoInstances(t *testing.T, db *data.DB) {
	q1, q2 := newQueue(t, db, nil), newQueue(t, db, nil)
	jobs.Schedule(q1, "shared", "*/5 * * * *", nothing)
	jobs.Schedule(q2, "shared", "*/5 * * * *", nothing)
	ctx := t.Context()
	if err := q1.Tick(ctx, at("2027-01-01T10:02:00Z")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for _, q := range []*jobs.Queue{q1, q2, q1, q2} {
		wg.Go(func() {
			if err := q.Tick(ctx, at("2027-01-01T10:06:00Z")); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := count(t, db, "name = 'shared'"); n != 1 {
		t.Errorf("%d jobs for one slot, want 1", n)
	}
}

func testScheduleCatchUp(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	jobs.Schedule(q, "catch-up", "*/5 * * * *", nothing)
	ctx := t.Context()
	q.Tick(ctx, at("2027-01-01T10:02:00Z"))
	// All instances were down from 10:02 to 10:21: three slots missed.
	q2 := newQueue(t, db, nil)
	jobs.Schedule(q2, "catch-up", "*/5 * * * *", nothing)
	if err := q2.Tick(ctx, at("2027-01-01T10:21:00Z")); err != nil {
		t.Fatal(err)
	}
	if n, k := count(t, db, "1 = 1"), count(t, db, "unique_key = ?", "schedule:catch-up:2027-01-01T10:20:00Z"); n != 1 || k != 1 {
		t.Errorf("%d jobs (%d for 10:20), want one, for the latest slot", n, k)
	}
}

func testRunSchedule(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	jobs.Schedule(q, "manual", "0 3 * * *", nothing)
	ctx := t.Context()
	q.Tick(ctx, at("2027-01-01T10:02:00Z"))
	if err := q.RunSchedule(ctx, "manual"); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "name = 'manual' AND unique_key IS NULL"); n != 1 {
		t.Errorf("%d jobs, want 1 without a unique key", n)
	}
	if got := lastSlot(t, db, "manual"); !got.Equal(at("2027-01-01T03:00:00Z")) {
		t.Errorf("RunSchedule moved the last slot to %v", got)
	}
	if err := q.RunSchedule(ctx, "unknown"); err == nil {
		t.Error("RunSchedule of an unknown schedule succeeded")
	}
	infos, err := q.Schedules(ctx)
	if err != nil || len(infos) != 1 || infos[0].Name != "manual" || infos[0].Spec != "0 3 * * *" || !infos[0].Last.Equal(at("2027-01-01T03:00:00Z")) || infos[0].Next.IsZero() {
		t.Errorf("Schedules = %+v, %v", infos, err)
	}
}

// logBuffer collects log output for a test.
type logBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func testUnlistedQueue(t *testing.T, db *data.DB) {
	var logs logBuffer
	q, err := jobs.NewQueue(db, jobs.DefaultConfig(), slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ran := make(chan struct{}, 1)
	j := jobs.Define(q, "unlisted", func(context.Context, Args) error { ran <- struct{}{}; return nil }, jobs.OnQueue("reports"))
	start(t, q)
	if !strings.Contains(logs.String(), "queue=reports") {
		t.Errorf("no warning naming the queue:\n%s", logs.String())
	}
	j.Enqueue(t.Context(), Args{})
	select {
	case <-ran:
	case <-time.After(3 * time.Second):
		t.Fatal("a job on an unlisted queue did not run")
	}
}

// A job whose process died during its last attempt fails: it is not
// taken again, to kill another instance.
func testExpiredLastAttempt(t *testing.T, db *data.DB) {
	q := newQueue(t, db, func(c *jobs.Config) { c.Poll = 20 * time.Millisecond })
	var ran atomic.Bool
	j := jobs.Define(q, "crasher", func(context.Context, Args) error { ran.Store(true); return nil }, jobs.MaxAttempts(2))
	ctx := t.Context()
	j.Enqueue(ctx, Args{})
	past := time.Now().Add(-time.Minute).UnixMilli()
	if _, err := db.Exec(ctx, "UPDATE tenon_jobs SET state = 'running', attempt = 2, locked_until = ?, locked_by = 'dead'", past); err != nil {
		t.Fatal(err)
	}
	start(t, q)
	eventually(t, 3*time.Second, "the job fails", func() bool { return only(t, q, "crasher").State == jobs.Failed })
	got := only(t, q, "crasher")
	if ran.Load() || got.Attempt != 2 || !strings.Contains(got.LastError, "stopped") || got.FinishedAt.IsZero() {
		t.Errorf("ran %v, %+v", ran.Load(), got)
	}
}

// A run that outlived its claim does not record its outcome over the run
// that took the job again.
func testStaleOutcome(t *testing.T, db *data.DB) {
	q := newQueue(t, db, func(c *jobs.Config) { c.Poll = 20 * time.Millisecond; c.Queues = map[string]int{"default": 2} })
	first, second := make(chan struct{}), make(chan struct{})
	started := make(chan int, 2)
	var calls atomic.Int64
	j := jobs.Define(q, "stale", func(context.Context, Args) error {
		n := calls.Add(1)
		started <- int(n)
		if n == 1 {
			<-first // ignores its context
			return nil
		}
		<-second
		return errors.New("second run failed")
	})
	ctx := t.Context()
	start(t, q)
	j.Enqueue(ctx, Args{})
	<-started
	past := time.Now().Add(-time.Minute).UnixMilli()
	if _, err := db.Exec(ctx, "UPDATE tenon_jobs SET locked_until = ?", past); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("the job was not taken again")
	}
	close(first)
	time.Sleep(200 * time.Millisecond)
	if got := only(t, q, "stale"); got.State != jobs.Running || got.Attempt != 2 {
		t.Errorf("the first run recorded over the second: %+v", got)
	}
	close(second)
	eventually(t, 3*time.Second, "the second run's retry", func() bool {
		got := only(t, q, "stale")
		return got.State == jobs.Queued && got.LastError == "second run failed"
	})
}

// A unique key too long for the column is refused, not truncated.
func testLongUniqueKey(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	j := jobs.Define(q, "long", noop)
	ctx := t.Context()
	if err := j.Enqueue(ctx, Args{}, jobs.Unique(strings.Repeat("k", 300))); err == nil || errors.Is(err, jobs.ErrDuplicate) {
		t.Errorf("err = %v, want a key-length error", err)
	}
	if n := count(t, db, "1 = 1"); n != 0 {
		t.Errorf("%d rows", n)
	}
	if err := j.Enqueue(ctx, Args{}, jobs.Unique(strings.Repeat("k", 200))); err != nil {
		t.Errorf("200-byte key: %v", err)
	}
}

func testDeleteFinished(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	j := jobs.Define(q, "mixed", noop)
	ctx := t.Context()
	for i := range 4 {
		if err := j.Enqueue(ctx, Args{N: i}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UnixMilli()
	for i, st := range []string{"done", "failed", "cancelled"} {
		if _, err := db.Exec(ctx, "UPDATE tenon_jobs SET state = ?, finished_at = ? WHERE args LIKE ?", st, now, fmt.Sprintf(`%%"N":%d%%`, i+1)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(ctx, "INSERT INTO tenon_schedules (name, last_slot) VALUES ('kept', ?)", now); err != nil {
		t.Fatal(err)
	}
	n, err := q.DeleteFinished(ctx)
	if err != nil || n != 3 {
		t.Fatalf("DeleteFinished = %d, %v; want 3", n, err)
	}
	if got := only(t, q, "mixed"); got.State != jobs.Queued {
		t.Errorf("left %+v, want the queued job", got)
	}
	var k int
	if err := db.QueryRow(ctx, "SELECT COUNT(*) FROM tenon_schedules").Scan(&k); err != nil || k != 1 {
		t.Errorf("schedules: %d, %v", k, err)
	}
}

func testOnChange(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	var changes atomic.Int64
	q.OnChange(func() { changes.Add(1) })
	fail := true
	j := jobs.Define(q, "watched", func(context.Context, Args) error {
		if fail {
			return jobs.Cancel(errors.New("no"))
		}
		return nil
	})
	ctx := t.Context()
	db.Tx(ctx, func(ctx context.Context) error {
		j.Enqueue(ctx, Args{})
		return errors.New("roll back")
	})
	if n := changes.Load(); n != 0 {
		t.Fatalf("%d changes after a rolled-back enqueue", n)
	}
	step := func(what string, f func() error) {
		t.Helper()
		before := changes.Load()
		if err := f(); err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if changes.Load() == before {
			t.Errorf("no change after %s", what)
		}
	}
	step("enqueue", func() error { return j.Enqueue(ctx, Args{}) })
	step("a failed run", func() error { return q.Drain(ctx) })
	id := only(t, q, "watched").ID
	fail = false
	step("Retry", func() error { return q.Retry(ctx, id) })
	step("a run", func() error { return q.Drain(ctx) })
	step("enqueue", func() error { return j.Enqueue(ctx, Args{N: 1}) })
	var queued int64
	for _, ji := range mustList(t, q) {
		if ji.State == jobs.Queued {
			queued = ji.ID
		}
	}
	step("CancelJob", func() error { return q.CancelJob(ctx, queued) })
	step("DeleteFinished", func() error { _, err := q.DeleteFinished(ctx); return err })
}

func mustList(t *testing.T, q *jobs.Queue) []jobs.JobInfo {
	t.Helper()
	l, err := q.List(t.Context(), jobs.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Operations inside an application transaction notify once it commits,
// and not at all when it rolls back.
func testOnChangeAfterCommit(t *testing.T, db *data.DB) {
	q := newQueue(t, db, nil)
	var changes atomic.Int64
	j := jobs.Define(q, "tx", noop)
	ctx := t.Context()
	j.Enqueue(ctx, Args{})
	id := only(t, q, "tx").ID
	q.OnChange(func() { changes.Add(1) })
	db.Tx(ctx, func(ctx context.Context) error {
		if err := q.CancelJob(ctx, id); err != nil {
			t.Fatal(err)
		}
		if n := changes.Load(); n != 0 {
			t.Errorf("%d changes before the commit", n)
		}
		return errors.New("roll back")
	})
	if n := changes.Load(); n != 0 {
		t.Errorf("%d changes after a rollback", n)
	}
	db.Tx(ctx, func(ctx context.Context) error {
		if _, err := q.DeleteFinished(ctx); err != nil {
			return err
		}
		return q.CancelJob(ctx, id)
	})
	if n := changes.Load(); n != 1 {
		t.Errorf("%d changes after the commit, want 1", n)
	}
}
