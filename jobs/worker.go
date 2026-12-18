package jobs

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/smxgit/tenon/observe"
)

// workers is the running part of a Queue, set by Start.
type workers struct {
	instance string
	stop     chan struct{}
	loops    sync.WaitGroup // fetch loops and maintenance
	busy     sync.WaitGroup // jobs running
	// jobCtx is the parent of every run; Stop cancels it when its
	// deadline passes.
	jobCtx    context.Context
	cancelAll context.CancelFunc
	// loopCtx is the context of the loops' own queries; Stop cancels it
	// first, so that a slow database cannot hold Stop.
	loopCtx     context.Context
	cancelLoops context.CancelFunc
	stopping    bool

	mu           sync.Mutex
	wakes        map[string]chan struct{}
	failingSince time.Time
	lastSweep    time.Time
}

func newInstanceID() string {
	b := make([]byte, 8)
	crand.Read(b)
	return hex.EncodeToString(b)
}

// queues returns the queues this instance runs, with their workers: the
// configured ones and those a definition uses, which get one worker.
func (q *Queue) queues() map[string]int {
	out := maps.Clone(q.cfg.Queues)
	for _, d := range q.defs {
		if _, ok := out[d.queue]; !ok {
			out[d.queue] = 1
		}
	}
	return out
}

// names returns the jobs defined on queue, which this instance claims.
func (q *Queue) names(queue string) []string {
	var out []string
	for _, d := range q.defs {
		if d.queue == queue {
			out = append(out, d.name)
		}
	}
	slices.Sort(out)
	return out
}

// lockFor is how long a claim on queue holds: the longest timeout of its
// jobs, plus a minute.
func (q *Queue) lockFor(queue string) time.Duration {
	d := q.cfg.Timeout
	for _, def := range q.defs {
		if def.queue == queue {
			d = max(d, def.timeout)
		}
	}
	return d + time.Minute
}

// Start runs the workers and the schedules, unless jobs.enabled is false.
func (q *Queue) Start(ctx context.Context) error {
	q.mu.Lock()
	q.started = true
	q.mu.Unlock()
	if !q.cfg.Enabled {
		return nil
	}
	jobCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	loopCtx, cancelLoops := context.WithCancel(context.WithoutCancel(ctx))
	w := &workers{instance: newInstanceID(), stop: make(chan struct{}), jobCtx: jobCtx, cancelAll: cancel,
		loopCtx: loopCtx, cancelLoops: cancelLoops, wakes: map[string]chan struct{}{}}
	queues := q.queues()
	for name := range queues {
		if _, listed := q.cfg.Queues[name]; !listed {
			q.log.Warn("jobs: queue not listed in jobs.queues: it runs 1 worker", "queue", name)
		}
		w.wakes[name] = make(chan struct{}, 1)
	}
	q.w = w
	for name, n := range queues {
		if len(q.names(name)) == 0 {
			continue
		}
		w.loops.Add(1)
		go q.fetchLoop(name, n)
	}
	w.loops.Add(1)
	go q.maintain()
	return nil
}

// Stop stops taking jobs and waits for running ones until ctx ends; it
// then cancels them and returns their rows to the queue, the attempt not
// counted.
func (q *Queue) Stop(ctx context.Context) error {
	w := q.w
	if w == nil {
		return nil
	}
	close(w.stop)
	w.cancelLoops()
	loopsDone := make(chan struct{})
	go func() { w.loops.Wait(); close(loopsDone) }()
	select {
	case <-loopsDone:
	case <-ctx.Done():
		w.cancelAll()
		return ctx.Err() // a driver that ignores its context
	}
	done := make(chan struct{})
	go func() { w.busy.Wait(); close(done) }()
	select {
	case <-done:
		w.cancelAll()
		return nil
	case <-ctx.Done():
	}
	w.mu.Lock()
	w.stopping = true
	w.mu.Unlock()
	w.cancelAll()
	select {
	case <-done:
	case <-time.After(2 * time.Second): // a job that ignores its context
	}
	return ctx.Err()
}

// CheckHealth reports a queue whose fetches have failed for over a
// minute, as when the database is unreachable.
func (q *Queue) CheckHealth(context.Context) error {
	w := q.w
	if w == nil {
		return nil
	}
	w.mu.Lock()
	since := w.failingSince
	w.mu.Unlock()
	if !since.IsZero() && time.Since(since) > time.Minute {
		return fmt.Errorf("jobs: fetching jobs has failed since %s", since.Format(time.RFC3339))
	}
	return nil
}

// wakeup tells the fetch loop of queue that a job is due.
func (q *Queue) wakeup(queue string) {
	w := q.w
	if w == nil {
		return
	}
	if c := w.wakes[queue]; c != nil {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

// stopped reports whether Stop began.
func (w *workers) stopped() bool {
	select {
	case <-w.stop:
		return true
	default:
		return false
	}
}

func (q *Queue) fetchLoop(queue string, n int) {
	w := q.w
	defer w.loops.Done()
	slots := make(chan struct{}, n)
	tick := time.NewTicker(q.cfg.Poll)
	defer tick.Stop()
	for {
		if free := n - len(slots); free > 0 {
			rows, err := q.claim(w.loopCtx, queue, free, w.instance)
			w.mu.Lock()
			if err != nil {
				if w.failingSince.IsZero() {
					w.failingSince = time.Now()
				}
				q.log.Error("jobs: fetch", "queue", queue, "err", err)
			} else {
				w.failingSince = time.Time{}
			}
			w.mu.Unlock()
			for _, r := range rows {
				slots <- struct{}{}
				w.busy.Add(1)
				go func() {
					defer w.busy.Done()
					q.run(w.jobCtx, r, w.instance)
					<-slots
					q.wakeup(queue) // a slot is free
				}()
			}
			if len(rows) == free && !w.stopped() {
				continue // more may be due
			}
		}
		select {
		case <-w.stop:
			return
		case <-tick.C:
		case <-w.wakes[queue]:
		}
	}
}

// maintain returns expired claims to the queue each poll and deletes old
// jobs at most once a minute.
func (q *Queue) maintain() {
	w := q.w
	defer w.loops.Done()
	tick := time.NewTicker(q.cfg.Poll)
	defer tick.Stop()
	for {
		now := time.Now()
		if err := q.releaseExpired(w.loopCtx, now); err != nil {
			q.log.Error("jobs: release expired claims", "err", err)
		}
		if err := q.Tick(w.loopCtx, now); err != nil {
			q.log.Error("jobs: schedules", "err", err)
		}
		if now.Sub(w.lastSweep) >= time.Minute {
			w.lastSweep = now
			if err := q.sweep(w.loopCtx, now); err != nil {
				q.log.Error("jobs: delete old jobs", "err", err)
			}
		}
		select {
		case <-w.stop:
			return
		case <-tick.C:
		}
	}
}

// Drain runs, in the caller, every due job and the jobs they enqueue,
// until none is due. Jobs whose time has not come, retries included,
// wait. It works before Start and with jobs.enabled false, for an
// application's own tests.
func (q *Queue) Drain(ctx context.Context) error {
	q.mu.Lock()
	queues := slices.Sorted(maps.Keys(q.queues()))
	q.mu.Unlock()
	instance := "drain-" + newInstanceID()
	for runs := 0; ; {
		if err := q.releaseExpired(ctx, time.Now()); err != nil {
			return err
		}
		claimed := 0
		for _, queue := range queues {
			rows, err := q.claim(ctx, queue, 100, instance)
			if err != nil {
				return err
			}
			for _, r := range rows {
				q.run(ctx, r, instance)
			}
			claimed += len(rows)
		}
		if claimed == 0 {
			return nil
		}
		if runs += claimed; runs > 100_000 {
			return errors.New("jobs: Drain ran 100000 jobs: jobs keep enqueuing jobs")
		}
	}
}

// run runs one claimed job and records how it ended.
func (q *Queue) run(parent context.Context, r row, instance string) {
	def := q.defs[r.Name]
	ctx, cancel := context.WithTimeout(parent, def.timeout)
	defer cancel()
	ctx = context.WithValue(ctx, infoKey{}, r.JobInfo)
	if tr, ok := observe.ParseTraceparent(r.traceparent); ok {
		ctx = observe.WithTrace(ctx, tr)
	}
	log := q.log.With("job_id", r.ID, "job", r.Name, "attempt", r.Attempt, "queue", r.Queue)
	err := protect(ctx, def.run, r.Args)
	now := time.Now()
	var outcome error
	switch {
	case err == nil:
		outcome = q.finish(r, instance, now)
	case q.stoppedRun(parent):
		outcome = q.release(r, instance)
	default:
		var cancelled cancelError
		var bad badArgs
		var retry retryError
		final := errors.As(err, &cancelled) || errors.As(err, &bad) || r.Attempt >= r.MaxAttempts
		if final {
			log.Error("jobs: job failed for good", "err", err)
			outcome = q.fail(r, instance, now, err)
			break
		}
		delay := backoff(r.Attempt, q.cfg.Backoff.Base, q.cfg.Backoff.Max, rand.Float64)
		if errors.As(err, &retry) {
			delay = retry.d
		}
		log.Warn("jobs: job failed, retrying", "err", err, "in", delay)
		outcome = q.retry(r, instance, now.Add(delay), err)
	}
	if outcome != nil {
		log.Error("jobs: record the outcome", "err", outcome)
	}
}

// stoppedRun reports a run that Stop cancelled.
func (q *Queue) stoppedRun(parent context.Context) bool {
	w := q.w
	if w == nil || parent.Err() == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stopping
}

// protect runs fn, turning a panic into an error with its stack.
func protect(ctx context.Context, fn func(context.Context, []byte) error, args []byte) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, strings.TrimSpace(string(debug.Stack())))
		}
	}()
	return fn(ctx, args)
}
