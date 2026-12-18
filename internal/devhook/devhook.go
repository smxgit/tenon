// Package devhook lets modules reach tenon dev without holding dev code:
// a dev build (tag tenondev) enables it and sets the hooks of each
// application, which modules read while installing. In other builds it
// stays disabled and every hook is nil.
package devhook

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

var enabled atomic.Bool

// Enable turns the hooks on; dev builds call it at init.
func Enable() { enabled.Store(true) }

// CaptureFunc takes an e-mail instead of sending it: the envelope and the
// exact bytes the mailer would send.
type CaptureFunc func(ctx context.Context, from string, to []string, raw []byte) error

// Preview is a template rendered with its sample data.
type Preview struct {
	Name, Subject, HTML, Text string
	// Error is why it could not be rendered, "" if it was.
	Error string
}

// MailSource is what the mail module shows the Dev UI.
type MailSource struct {
	// Names lists the templates.
	Names func() []string
	// Render renders a template with its sample data; false if there is
	// no template of that name.
	Render func(name string) (Preview, bool)
}

// Job is a job as the Dev UI shows it.
type Job struct {
	ID                   int64
	Name, Queue, State   string
	Attempt, MaxAttempts int
	RunAt, CreatedAt     time.Time
	FinishedAt           time.Time // zero while it has not ended
	Args                 []byte    // JSON
	LastError            string
}

// Schedule is a schedule as the Dev UI shows it.
type Schedule struct {
	Name, Spec, Timezone string
	// Next is the next slot; Last the last one enqueued, zero if none.
	Next, Last time.Time
}

// ErrNotFound reports no such job or schedule; ErrConflict, an action on
// a job in another state, the reason wrapped with it.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// JobsSource is what the jobs module shows the Dev UI, and the actions it
// offers there.
type JobsSource struct {
	// List returns the newest jobs, filtered by state and queue when set.
	List func(ctx context.Context, state, queue string) ([]Job, error)
	// Get returns a job, or ErrNotFound.
	Get func(ctx context.Context, id int64) (Job, error)
	// Stats counts the jobs by queue, then state.
	Stats func(ctx context.Context) (map[string]map[string]int, error)
	// Schedules lists the schedules.
	Schedules func(ctx context.Context) ([]Schedule, error)
	// Retry queues a failed job again; Cancel cancels a queued one.
	Retry, Cancel func(ctx context.Context, id int64) error
	// RunSchedule enqueues a schedule's job now, or returns ErrNotFound.
	RunSchedule func(ctx context.Context, name string) error
	// DeleteFinished deletes the ended jobs and returns how many.
	DeleteFinished func(ctx context.Context) (int, error)
}

type hooks struct {
	capture     CaptureFunc
	mail        MailSource
	jobs        JobsSource
	jobsChanged func()
}

var (
	mu   sync.Mutex
	apps = map[any]*hooks{}
)

func get(app any) *hooks {
	h := apps[app]
	if h == nil {
		h = &hooks{}
		apps[app] = h
	}
	return h
}

// SetCapture sets the capture of app's e-mail; a no-op when disabled.
func SetCapture(app any, f CaptureFunc) {
	if !enabled.Load() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	get(app).capture = f
}

// Capture returns the capture of app's e-mail, nil for none.
func Capture(app any) CaptureFunc {
	mu.Lock()
	defer mu.Unlock()
	if h := apps[app]; h != nil {
		return h.capture
	}
	return nil
}

// SetMail sets the templates of app's mail module; a no-op when disabled.
func SetMail(app any, s MailSource) {
	if !enabled.Load() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	get(app).mail = s
}

// Mail returns the templates of app's mail module; zero for none.
func Mail(app any) MailSource {
	mu.Lock()
	defer mu.Unlock()
	if h := apps[app]; h != nil {
		return h.mail
	}
	return MailSource{}
}

// SetJobs sets the source of app's jobs module; a no-op when disabled.
func SetJobs(app any, s JobsSource) {
	if !enabled.Load() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	get(app).jobs = s
}

// Jobs returns the source of app's jobs module; zero for none.
func Jobs(app any) JobsSource {
	mu.Lock()
	defer mu.Unlock()
	if h := apps[app]; h != nil {
		return h.jobs
	}
	return JobsSource{}
}

// SetJobsChanged sets the function the jobs module of app calls after each
// change of a job; a no-op when disabled.
func SetJobsChanged(app any, f func()) {
	if !enabled.Load() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	get(app).jobsChanged = f
}

// JobsChanged returns the function set by SetJobsChanged, nil for none.
func JobsChanged(app any) func() {
	mu.Lock()
	defer mu.Unlock()
	if h := apps[app]; h != nil {
		return h.jobsChanged
	}
	return nil
}

// Forget drops the hooks of app, when it stops.
func Forget(app any) {
	mu.Lock()
	defer mu.Unlock()
	delete(apps, app)
}
