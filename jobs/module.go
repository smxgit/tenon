package jobs

import (
	"context"
	"errors"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/internal/devhook"
)

// Module returns the jobs module on db, the application's database:
//
//	db := a.Database(sqlite.Driver())
//	a.Install(jobs.Module(db))
//	q := a.Need[*jobs.Queue]()
//
// It binds jobs.* and provides a *Queue, which starts after the database,
// once its migrations ran, and stops before it. The tables come from the
// migration tenon add jobs creates.
func Module(db *data.DB) tenon.Module { return module{db} }

type module struct{ db *data.DB }

// Install binds jobs.*, then adds and provides the queue.
func (m module) Install(a *tenon.App) error {
	c, err := config.BindErr[Config](a.Config(), "jobs")
	if err != nil {
		return err
	}
	q, err := NewQueue(m.db, c, a.Logger())
	if err != nil {
		return err
	}
	a.Add("jobs", component{q})
	a.Provide(q)
	devhook.SetJobs(a, q.devSource())
	if f := devhook.JobsChanged(a); f != nil {
		q.OnChange(f)
	}
	return nil
}

// devSource is what the Dev UI shows of q, under tenon dev.
func (q *Queue) devSource() devhook.JobsSource {
	view := func(j JobInfo) devhook.Job {
		return devhook.Job{ID: j.ID, Name: j.Name, Queue: j.Queue, State: string(j.State), Attempt: j.Attempt,
			MaxAttempts: j.MaxAttempts, RunAt: j.RunAt, CreatedAt: j.CreatedAt, FinishedAt: j.FinishedAt,
			Args: j.Args, LastError: j.LastError}
	}
	// dev maps the errors of the jobs package to those of the Dev UI.
	dev := func(err error) error {
		var se stateError
		switch {
		case errors.Is(err, data.ErrNotFound):
			return devError(devhook.ErrNotFound, err)
		case errors.As(err, &se):
			return devError(devhook.ErrConflict, err)
		}
		return err
	}
	return devhook.JobsSource{
		List: func(ctx context.Context, state, queue string) ([]devhook.Job, error) {
			list, err := q.List(ctx, Filter{State: State(state), Queue: queue})
			out := make([]devhook.Job, 0, len(list))
			for _, j := range list {
				out = append(out, view(j))
			}
			return out, err
		},
		Get: func(ctx context.Context, id int64) (devhook.Job, error) {
			j, err := q.Get(ctx, id)
			return view(j), dev(err)
		},
		Stats: func(ctx context.Context) (map[string]map[string]int, error) {
			st, err := q.Stats(ctx)
			out := map[string]map[string]int{}
			for queue, m := range st {
				out[queue] = map[string]int{}
				for s, n := range m {
					out[queue][string(s)] = n
				}
			}
			return out, err
		},
		Schedules: func(ctx context.Context) ([]devhook.Schedule, error) {
			list, err := q.Schedules(ctx)
			out := make([]devhook.Schedule, 0, len(list))
			for _, s := range list {
				out = append(out, devhook.Schedule{Name: s.Name, Spec: s.Spec, Timezone: s.Timezone, Next: s.Next, Last: s.Last})
			}
			return out, err
		},
		Retry:          func(ctx context.Context, id int64) error { return dev(q.Retry(ctx, id)) },
		Cancel:         func(ctx context.Context, id int64) error { return dev(q.CancelJob(ctx, id)) },
		RunSchedule:    func(ctx context.Context, name string) error { return dev(q.RunSchedule(ctx, name)) },
		DeleteFinished: q.DeleteFinished,
	}
}

// component starts the queue after checking its tables.
type component struct{ q *Queue }

func (c component) Start(ctx context.Context) error {
	if err := c.q.Check(ctx); err != nil {
		return err
	}
	return c.q.Start(ctx)
}

func (c component) Stop(ctx context.Context) error        { return c.q.Stop(ctx) }
func (c component) CheckHealth(ctx context.Context) error { return c.q.CheckHealth(ctx) }

// devError is err, its text unchanged, that also is kind for errors.Is.
func devError(kind, err error) error { return kindError{kind, err} }

type kindError struct{ kind, err error }

func (e kindError) Error() string   { return e.err.Error() }
func (e kindError) Unwrap() []error { return []error{e.kind, e.err} }
