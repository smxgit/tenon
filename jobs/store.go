package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strings"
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
	switch {
	case e.key != "":
		unique = e.key
	case e.unique != "":
		unique = def.name + ":" + e.unique
	}
	if unique != nil {
		if k := unique.(string); len(k) > maxKey {
			return fmt.Errorf("jobs: %s: the unique key %q… is longer than %d bytes", def.name, k[:32], maxKey)
		}
		verb, suffix = q.ignore()
	}
	//tenon:allow sql-concat constant columns and the dialect's INSERT IGNORE form, values are placeholders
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
	q.db.AfterCommit(ctx, func() { q.wakeup(def.queue); q.notifyChange() })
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

// maxKey is the longest unique key, name included: the column is
// VARCHAR(255), which MySQL would truncate.
const maxKey = 255

// maxError is the longest last_error stored: TEXT holds 64 KiB on MySQL.
const maxError = 16 << 10

func errorText(err error) string {
	s := err.Error()
	if len(s) > maxError {
		s = s[:maxError]
	}
	return strings.ToValidUTF8(s, "")
}

// marks returns n placeholders separated by commas.
func marks(n int) string { return strings.TrimSuffix(strings.Repeat("?, ", n), ", ") }

// claim takes up to n due jobs of queue, among those this instance
// defines, for instance.
func (q *Queue) claim(ctx context.Context, queue string, n int, instance string) ([]row, error) {
	names := q.names(queue)
	if len(names) == 0 || n <= 0 {
		return nil, nil
	}
	now := time.Now()
	until := ms(now.Add(q.lockFor(queue)))
	args := []any{queue, ms(now)}
	for _, name := range names {
		args = append(args, name)
	}
	pick := "FROM tenon_jobs WHERE queue = ? AND state = 'queued' AND run_at <= ? AND name IN (" + marks(len(names)) + ")" +
		fmt.Sprintf(" ORDER BY run_at, id LIMIT %d", n)
	if q.db.Dialect().Name() == "sqlite" {
		rows, err := dataAll(ctx, q, "UPDATE tenon_jobs SET state = 'running', attempt = attempt + 1, locked_until = ?, locked_by = ?"+
			" WHERE id IN (SELECT id "+pick+") RETURNING "+columns, append([]any{until, instance}, args...)...)
		if err != nil {
			return nil, err
		}
		if len(rows) > 0 {
			q.notifyChange()
		}
		return rows, nil
	}
	var out []row
	err := q.db.Tx(ctx, func(ctx context.Context) error {
		rows, err := dataAll(ctx, q, "SELECT "+columns+" "+pick+" FOR UPDATE SKIP LOCKED", args...)
		if err != nil || len(rows) == 0 {
			out = nil
			return err
		}
		ids := []any{until, instance}
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		//tenon:allow sql-concat one ? per claimed id
		if _, err := q.db.Exec(ctx, "UPDATE tenon_jobs SET state = 'running', attempt = attempt + 1, locked_until = ?, locked_by = ?"+
			" WHERE id IN ("+marks(len(rows))+")", ids...); err != nil {
			return err
		}
		for i := range rows {
			rows[i].Attempt++
			rows[i].State = Running
		}
		out = rows
		return nil
	})
	if err != nil {
		return nil, err // the commit may have failed: the rows are not ours
	}
	if len(out) > 0 {
		q.notifyChange()
	}
	return out, nil
}

func dataAll(ctx context.Context, q *Queue, query string, args ...any) ([]row, error) {
	//tenon:allow sql-concat callers pass constant SQL, values are placeholders
	return data.All(ctx, q.db, scanRow, query, args...)
}

// releaseExpired returns to the queue the jobs whose claim expired: their
// instance died or is stuck. It reads them first, then updates each by
// id: a range UPDATE would lock index gaps on MySQL each poll, and
// deadlock with the workers recording outcomes.
func (q *Queue) releaseExpired(ctx context.Context, now time.Time) error {
	type expired struct {
		id   int64
		last bool
	}
	rows, err := data.All(ctx, q.db, func(r data.Row, e *expired) error {
		var attempt, max int
		err := r.Scan(&e.id, &attempt, &max)
		e.last = attempt >= max
		return err
	}, "SELECT id, attempt, max_attempts FROM tenon_jobs WHERE state = 'running' AND locked_until < ? LIMIT 1000", ms(now))
	if err != nil {
		return err
	}
	const still = " WHERE id = ? AND state = 'running' AND locked_until < ?"
	for _, e := range rows {
		if e.last {
			// On its last attempt, the job may be what killed the
			// instance: it fails rather than kill another.
			_, err = q.db.Exec(ctx, "UPDATE tenon_jobs SET state = 'failed', finished_at = ?, last_error = ?, unique_key = NULL, locked_until = NULL, locked_by = NULL"+still,
				ms(now), "the instance running it stopped during the last attempt", e.id, ms(now))
		} else {
			_, err = q.db.Exec(ctx, "UPDATE tenon_jobs SET state = 'queued', locked_until = NULL, locked_by = NULL"+still, e.id, ms(now))
		}
		if err != nil {
			return err
		}
	}
	if len(rows) > 0 {
		q.notifyChange()
	}
	return nil
}

// update records how a run of r ended, if instance still holds it for
// the same attempt: a run that outlived its claim, the job since taken
// again, records nothing.
func (q *Queue) update(r row, instance, set string, args ...any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// In a Tx, so that a deadlock is retried rather than leave the job
	// running until its claim expires.
	var n int64
	err := q.db.Tx(ctx, func(ctx context.Context) error {
		//tenon:allow sql-concat constant SET clauses from this file, values are placeholders
		res, err := q.db.Exec(ctx, "UPDATE tenon_jobs SET "+set+" WHERE id = ? AND locked_by = ? AND attempt = ? AND state = 'running'",
			append(args, r.ID, instance, r.Attempt)...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	if err != nil {
		return err
	}
	if n > 0 {
		q.notifyChange()
	}
	if n == 0 {
		q.log.Warn("jobs: the run outlived its claim: its outcome is dropped", "job_id", r.ID, "job", r.Name, "attempt", r.Attempt)
	}
	return nil
}

func (q *Queue) finish(r row, instance string, now time.Time) error {
	return q.update(r, instance, "state = 'done', finished_at = ?, unique_key = NULL, locked_until = NULL", ms(now))
}

func (q *Queue) release(r row, instance string) error {
	return q.update(r, instance, "state = 'queued', attempt = attempt - 1, locked_until = NULL, locked_by = NULL")
}

func (q *Queue) fail(r row, instance string, now time.Time, err error) error {
	return q.update(r, instance, "state = 'failed', finished_at = ?, last_error = ?, unique_key = NULL, locked_until = NULL",
		ms(now), errorText(err))
}

func (q *Queue) retry(r row, instance string, at time.Time, err error) error {
	return q.update(r, instance, "state = 'queued', run_at = ?, last_error = ?, locked_until = NULL, locked_by = NULL",
		ms(at), errorText(err))
}

// sweep deletes ended jobs past their retention.
func (q *Queue) sweep(ctx context.Context, now time.Time) error {
	if _, err := q.deleteEnded(ctx, "'done', 'cancelled'", ms(now.Add(-q.cfg.Retention.Done))); err != nil {
		return err
	}
	_, err := q.deleteEnded(ctx, "'failed'", ms(now.Add(-q.cfg.Retention.Failed)))
	return err
}

// DeleteFinished deletes every done, cancelled and failed job, and
// returns how many. Schedules keep their last slot.
func (q *Queue) DeleteFinished(ctx context.Context) (int, error) {
	return q.deleteEnded(ctx, "'done', 'cancelled', 'failed'", math.MaxInt64)
}

// deleteEnded deletes the jobs in states, a constant list, that finished
// before before (Unix ms), 1000 at a time.
func (q *Queue) deleteEnded(ctx context.Context, states string, before int64) (int, error) {
	total := 0
	defer func() {
		if total > 0 {
			q.db.AfterCommit(ctx, q.notifyChange)
		}
	}()
	for {
		//tenon:allow sql-concat constant state lists, values are placeholders
		ids, err := data.All(ctx, q.db, func(r data.Row, id *any) error {
			var n int64
			err := r.Scan(&n)
			*id = n
			return err
		}, "SELECT id FROM tenon_jobs WHERE state IN ("+states+") AND finished_at < ? LIMIT 1000", before)
		if err != nil {
			return total, err
		}
		if len(ids) == 0 {
			return total, nil
		}
		//tenon:allow sql-concat one ? per deleted id
		if _, err := q.db.Exec(ctx, "DELETE FROM tenon_jobs WHERE id IN ("+marks(len(ids))+")", ids...); err != nil {
			return total, err
		}
		total += len(ids)
		if len(ids) < 1000 {
			return total, nil
		}
	}
}
