package jobs

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/smxgit/tenon/web"
)

var nameRE = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// ErrDuplicate is what Enqueue returns when Unique skipped the job: a job
// of the same name with the same key is queued or running.
var ErrDuplicate = errors.New("jobs: a job with this unique key is already queued or running")

// State is where a job stands.
type State string

// The states of a job.
const (
	Queued    State = "queued"
	Running   State = "running"
	Done      State = "done"
	Failed    State = "failed"
	Cancelled State = "cancelled"
)

// JobInfo describes a job, as stored.
type JobInfo struct {
	ID                   int64
	Name, Queue          string
	State                State
	Attempt, MaxAttempts int
	RunAt, CreatedAt     time.Time
	// FinishedAt is zero until the job is done, failed or cancelled.
	FinishedAt time.Time
	// Args are the arguments as JSON.
	Args      []byte
	LastError string
}

// definition is what Define and Schedule record.
type definition struct {
	name, queue string
	maxAttempts int
	timeout     time.Duration
	run         func(ctx context.Context, args []byte) error
	sched       *spec
	specText    string
}

// Option sets how the jobs of a Define or Schedule run.
type Option func(*definition)

// OnQueue runs the jobs on the named queue, whose workers jobs.queues
// counts; the default queue is "default".
func OnQueue(name string) Option { return func(d *definition) { d.queue = name } }

// MaxAttempts sets how many times a job runs before it fails for good;
// the default is jobs.max-attempts.
func MaxAttempts(n int) Option { return func(d *definition) { d.maxAttempts = n } }

// Timeout sets the deadline of each run; the default is jobs.timeout.
func Timeout(d time.Duration) Option { return func(def *definition) { def.timeout = d } }

// enqueue holds the options of one Enqueue.
type enqueue struct {
	at     time.Time
	delay  time.Duration
	unique string
	// key is a unique key used as is, for schedule slots.
	key string
}

// EnqueueOption changes one Enqueue.
type EnqueueOption func(*enqueue)

// In runs the job no sooner than d from now.
func In(d time.Duration) EnqueueOption { return func(e *enqueue) { e.delay = d } }

// At runs the job no sooner than t.
func At(t time.Time) EnqueueOption { return func(e *enqueue) { e.at = t } }

// Unique skips the job, with ErrDuplicate, when a job of the same name
// with the same key is queued or running.
func Unique(key string) EnqueueOption { return func(e *enqueue) { e.unique = key } }

// Job is a defined job whose arguments are In.
type Job[In any] struct {
	q   *Queue
	def *definition
}

// Define records the job name, run by fn, on q. It is called while wiring
// and panics on a name that is not 1 to 64 characters of a-z, 0-9, _ and
// -, on a name already defined, and once q has started.
//
// A job runs at least once: when an instance dies while it runs, it runs
// again, so fn must be safe to run twice. An error from fn retries the
// job with growing delays; see Cancel and RetryIn. fn's context carries
// the job's deadline, its Info, and the trace of the request that
// enqueued it.
func Define[In any](q *Queue, name string, fn func(context.Context, In) error, opts ...Option) *Job[In] {
	def := q.define(name, opts)
	def.run = func(ctx context.Context, b []byte) error {
		var in In
		if err := web.Unmarshal(b, &in); err != nil {
			return badArgs{err}
		}
		return fn(ctx, in)
	}
	return &Job[In]{q: q, def: def}
}

// Enqueue records a job with the arguments in, on the database of ctx:
// inside a data.DB transaction, the job is committed or rolled back with
// it. It returns ErrDuplicate when Unique skipped the job.
func (j *Job[In]) Enqueue(ctx context.Context, in In, opts ...EnqueueOption) error {
	b, err := web.Marshal(&in)
	if err != nil {
		return fmt.Errorf("jobs: %s: encode the arguments: %w", j.def.name, err)
	}
	var e enqueue
	for _, o := range opts {
		o(&e)
	}
	return j.q.insert(ctx, j.def, b, e)
}

type infoKey struct{}

// Info returns the job that ctx runs, in a job's function.
func Info(ctx context.Context) (JobInfo, bool) {
	ji, ok := ctx.Value(infoKey{}).(JobInfo)
	return ji, ok
}

// cancelError fails a job without retrying.
type cancelError struct{ err error }

func (e cancelError) Error() string { return e.err.Error() }
func (e cancelError) Unwrap() error { return e.err }

// Cancel wraps err so that the job fails at once, without retrying.
func Cancel(err error) error { return cancelError{err} }

// retryError retries a job after a given delay.
type retryError struct {
	d   time.Duration
	err error
}

func (e retryError) Error() string { return e.err.Error() }
func (e retryError) Unwrap() error { return e.err }

// RetryIn wraps err so that the next attempt runs after d instead of the
// computed delay.
func RetryIn(d time.Duration, err error) error { return retryError{d, err} }

// badArgs is arguments that no longer decode: retrying cannot help.
type badArgs struct{ err error }

func (e badArgs) Error() string { return "decode the arguments: " + e.err.Error() }
func (e badArgs) Unwrap() error { return e.err }
