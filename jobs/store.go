package jobs

import (
	"context"
	"database/sql"
	"time"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/observe"
)

// columns are the columns of tenon_jobs, in the order scanJob reads.
const columns = "id, name, queue, args, state, attempt, max_attempts, run_at, locked_until, locked_by, unique_key, last_error, traceparent, created_at, finished_at"

// ms is t as stored: Unix milliseconds.
func ms(t time.Time) int64 { return t.UnixMilli() }

func fromMS(n int64) time.Time { return time.UnixMilli(n).UTC() }

// row is a stored job with what JobInfo leaves out.
type row struct {
	JobInfo
	traceparent string
}

func scanRow(r data.Row, j *row) error {
	var args, state string
	var runAt, created int64
	var lockedUntil, finished sql.NullInt64
	var lockedBy, unique sql.NullString
	if err := r.Scan(&j.ID, &j.Name, &j.Queue, &args, &state, &j.Attempt, &j.MaxAttempts, &runAt,
		&lockedUntil, &lockedBy, &unique, &j.LastError, &j.traceparent, &created, &finished); err != nil {
		return err
	}
	j.Args, j.State, j.RunAt, j.CreatedAt = []byte(args), State(state), fromMS(runAt), fromMS(created)
	if finished.Valid {
		j.FinishedAt = fromMS(finished.Int64)
	}
	return nil
}

func scanJob(r data.Row, j *JobInfo) error {
	var x row
	err := scanRow(r, &x)
	*j = x.JobInfo
	return err
}

// traceparent formats the trace of ctx as a W3C traceparent header.
func traceparent(ctx context.Context) string {
	tr, ok := observe.TraceFrom(ctx)
	if !ok {
		return ""
	}
	flags := "00"
	if tr.Sampled {
		flags = "01"
	}
	return "00-" + tr.TraceID + "-" + tr.SpanID + "-" + flags
}

// insert records a job of def.
func (q *Queue) insert(ctx context.Context, def *definition, args []byte, e enqueue) error {
	now := time.Now()
	runAt := now
	switch {
	case !e.at.IsZero():
		runAt = e.at
	case e.delay > 0:
		runAt = now.Add(e.delay)
	}
	var unique any
	verb, suffix := "INSERT INTO", ""
	if e.unique != "" {
		unique = def.name + ":" + e.unique
		verb, suffix = q.ignore()
	}
	res, err := q.db.Exec(ctx, verb+" tenon_jobs (name, queue, args, state, attempt, max_attempts, run_at, unique_key, last_error, traceparent, created_at)"+
		" VALUES (?, ?, ?, 'queued', 0, ?, ?, ?, '', ?, ?)"+suffix,
		def.name, def.queue, string(args), def.maxAttempts, ms(runAt), unique, traceparent(ctx), ms(now))
	if err != nil {
		return err
	}
	if unique != nil {
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrDuplicate
		}
	}
	q.db.AfterCommit(ctx, q.wakeup)
	return nil
}

// ignore returns the insert that skips a row whose unique key exists,
// without failing a surrounding transaction.
func (q *Queue) ignore() (verb, suffix string) {
	switch q.db.Dialect().Name() {
	case "pg":
		return "INSERT INTO", " ON CONFLICT DO NOTHING"
	case "mysql":
		return "INSERT IGNORE INTO", ""
	}
	return "INSERT OR IGNORE INTO", ""
}
