// Package jobstest is the database suite of package jobs: each database
// starter runs it on its own database.
package jobstest

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/internal/jobschema"
	"github.com/smxgit/tenon/jobs"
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
