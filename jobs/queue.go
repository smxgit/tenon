package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/smxgit/tenon/data"
)

// BackoffConfig is jobs.backoff: the delay before attempt n+1 is
// Base × 2^(n-1), at most Max, ±10%.
type BackoffConfig struct {
	// Base is the delay after the first failure.
	Base time.Duration `cfg:"base" default:"15s"`
	// Max caps the delay.
	Max time.Duration `cfg:"max" default:"6h"`
}

// RetentionConfig is jobs.retention: how long ended jobs are kept.
type RetentionConfig struct {
	// Done is how long done and cancelled jobs are kept.
	Done time.Duration `cfg:"done" default:"24h"`
	// Failed is how long failed jobs are kept.
	Failed time.Duration `cfg:"failed" default:"720h"`
}

// Config is jobs.*: the queues and how jobs run.
type Config struct {
	// Queues are the queues this instance runs, with their number of
	// workers; empty means default: 10.
	Queues map[string]int `cfg:"queues"`
	// Poll is how often each queue looks for due jobs.
	Poll time.Duration `cfg:"poll" default:"1s"`
	// MaxAttempts is how many times a job runs before it fails for good.
	MaxAttempts int `cfg:"max-attempts" default:"10"`
	// Timeout is the deadline of each run.
	Timeout time.Duration `cfg:"timeout" default:"5m"`
	// Backoff sets the delays between attempts.
	Backoff BackoffConfig `cfg:"backoff"`
	// Timezone is the zone of the schedules, such as Europe/Paris.
	Timezone string `cfg:"timezone" default:"UTC"`
	// Retention sets how long ended jobs are kept.
	Retention RetentionConfig `cfg:"retention"`
	// Enabled runs workers and schedules on this instance; false still
	// lets it enqueue, for instances that only serve requests.
	Enabled bool `cfg:"enabled" default:"true"`
}

// DefaultConfig returns the configuration the defaults of jobs.* give.
func DefaultConfig() Config {
	return Config{
		Queues: map[string]int{"default": 10}, Poll: time.Second, MaxAttempts: 10, Timeout: 5 * time.Minute,
		Backoff:  BackoffConfig{Base: 15 * time.Second, Max: 6 * time.Hour},
		Timezone: "UTC", Retention: RetentionConfig{Done: 24 * time.Hour, Failed: 720 * time.Hour}, Enabled: true,
	}
}

// Queue runs the jobs of one database. It is a lifecycle component: Start
// runs its workers and schedules, Stop ends them.
type Queue struct {
	db  *data.DB
	cfg Config
	log *slog.Logger
	loc *time.Location

	mu      sync.Mutex
	defs    map[string]*definition
	started bool
	w       *workers // set by Start
	// seen is the last slot Tick handled for each schedule, so that it
	// goes to the database once per slot.
	seen map[string]time.Time
	// onChange is called after each change of a job.
	onChange func()
}

// OnChange sets f, called after each change of a job, once committed:
// enqueued, claimed, ended, retried or cancelled, deleted. Set it before
// Start; f must be quick, as it runs in the worker that made the change.
// The Dev UI uses it to refresh its page.
func (q *Queue) OnChange(f func()) {
	q.mu.Lock()
	q.onChange = f
	q.mu.Unlock()
}

// notifyChange calls the OnChange function, if any.
func (q *Queue) notifyChange() {
	q.mu.Lock()
	f := q.onChange
	q.mu.Unlock()
	if f != nil {
		f()
	}
}

// NewQueue returns a queue of the jobs stored in db. A zero duration or
// count in c takes its default; an unknown time zone or a queue with no
// worker is an error.
func NewQueue(db *data.DB, c Config, log *slog.Logger) (*Queue, error) {
	d := DefaultConfig()
	if len(c.Queues) == 0 {
		c.Queues = d.Queues
	}
	for name, n := range c.Queues {
		if n < 1 {
			return nil, fmt.Errorf("jobs.queues.%s: %d workers: want at least 1", name, n)
		}
	}
	for _, f := range []struct{ v, def *time.Duration }{
		{&c.Poll, &d.Poll}, {&c.Timeout, &d.Timeout}, {&c.Backoff.Base, &d.Backoff.Base},
		{&c.Backoff.Max, &d.Backoff.Max}, {&c.Retention.Done, &d.Retention.Done}, {&c.Retention.Failed, &d.Retention.Failed},
	} {
		if *f.v <= 0 {
			*f.v = *f.def
		}
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = d.MaxAttempts
	}
	if c.Timezone == "" {
		c.Timezone = "UTC"
	}
	loc, err := time.LoadLocation(c.Timezone)
	if err != nil {
		return nil, fmt.Errorf("jobs.timezone: %w", err)
	}
	return &Queue{db: db, cfg: c, log: log, loc: loc, defs: map[string]*definition{}, seen: map[string]time.Time{}}, nil
}

// define records a job definition, or panics.
func (q *Queue) define(name string, opts []Option) *definition {
	if !nameRE.MatchString(name) {
		panic(fmt.Sprintf("jobs: job name %q: want 1 to 64 characters of a-z, 0-9, _ and -", name))
	}
	def := &definition{name: name, queue: "default", maxAttempts: q.cfg.MaxAttempts, timeout: q.cfg.Timeout}
	for _, o := range opts {
		o(def)
	}
	if !nameRE.MatchString(def.queue) {
		panic(fmt.Sprintf("jobs: job %s: queue name %q: want 1 to 64 characters of a-z, 0-9, _ and -", name, def.queue))
	}
	if def.maxAttempts < 1 || def.timeout <= 0 {
		panic(fmt.Sprintf("jobs: job %s: MaxAttempts and Timeout must be positive", name))
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.started {
		panic(fmt.Sprintf("jobs: job %s: defined after the queue started; define jobs while wiring", name))
	}
	if _, dup := q.defs[name]; dup {
		panic(fmt.Sprintf("jobs: job %s is defined twice", name))
	}
	q.defs[name] = def
	return def
}

// Filter selects jobs for List.
type Filter struct {
	// State and Queue, when set, select the jobs in them.
	State State
	Queue string
	// Limit is the most jobs returned, 100 when 0.
	Limit int
}

// Check verifies that the jobs tables exist with their columns.
func (q *Queue) Check(ctx context.Context) error {
	for _, query := range []string{"SELECT " + columns + " FROM tenon_jobs WHERE 1 = 0", "SELECT name, last_slot FROM tenon_schedules WHERE 1 = 0"} {
		//tenon:allow sql-concat constant column list, no value in it
		rows, err := q.db.Query(ctx, query)
		if err != nil {
			return fmt.Errorf("jobs: tenon_jobs is missing: run the migrations (tenon add jobs created them): %w", err)
		}
		rows.Close()
	}
	return nil
}

// Get returns the job id, or data.ErrNotFound.
func (q *Queue) Get(ctx context.Context, id int64) (JobInfo, error) {
	return data.One(ctx, q.db, scanJob, "SELECT "+columns+" FROM tenon_jobs WHERE id = ?", id)
}

// List returns jobs, newest first.
func (q *Queue) List(ctx context.Context, f Filter) ([]JobInfo, error) {
	query, args := "SELECT "+columns+" FROM tenon_jobs WHERE 1 = 1", []any{}
	if f.State != "" {
		query += " AND state = ?"
		args = append(args, string(f.State))
	}
	if f.Queue != "" {
		query += " AND queue = ?"
		args = append(args, f.Queue)
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	query += fmt.Sprintf(" ORDER BY id DESC LIMIT %d", limit)
	//tenon:allow sql-concat the filter adds only constant clauses with ? placeholders
	return data.All(ctx, q.db, scanJob, query, args...)
}

// Stats returns the number of jobs by queue and state.
func (q *Queue) Stats(ctx context.Context) (map[string]map[State]int, error) {
	rows, err := q.db.Query(ctx, "SELECT queue, state, COUNT(*) FROM tenon_jobs GROUP BY queue, state")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[State]int{}
	for rows.Next() {
		var queue, state string
		var n int
		if err := rows.Scan(&queue, &state, &n); err != nil {
			return nil, err
		}
		if out[queue] == nil {
			out[queue] = map[State]int{}
		}
		out[queue][State(state)] = n
	}
	return out, rows.Err()
}

// Retry queues the failed job id again, from its first attempt.
func (q *Queue) Retry(ctx context.Context, id int64) error {
	res, err := q.db.Exec(ctx, "UPDATE tenon_jobs SET state = 'queued', attempt = 0, run_at = ?, finished_at = NULL WHERE id = ? AND state = 'failed'",
		ms(time.Now()), id)
	return q.changed(ctx, res, err, id, Failed)
}

// CancelJob cancels the queued job id.
func (q *Queue) CancelJob(ctx context.Context, id int64) error {
	res, err := q.db.Exec(ctx, "UPDATE tenon_jobs SET state = 'cancelled', unique_key = NULL, finished_at = ? WHERE id = ? AND state = 'queued'",
		ms(time.Now()), id)
	return q.changed(ctx, res, err, id, Queued)
}

// changed reports an update of job id that found it in another state
// than want.
func (q *Queue) changed(ctx context.Context, res interface{ RowsAffected() (int64, error) }, err error, id int64, want State) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		if err == nil {
			q.db.AfterCommit(ctx, q.notifyChange)
		}
		return err
	}
	ji, err := q.Get(ctx, id)
	if err != nil {
		return err
	}
	return stateError{id, ji.State, want}
}

// stateError is an operation on a job in another state.
type stateError struct {
	id        int64
	got, want State
}

func (e stateError) Error() string {
	return fmt.Sprintf("jobs: job %d is %s, not %s", e.id, e.got, e.want)
}
