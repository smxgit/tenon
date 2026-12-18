package jobs

import (
	"context"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/data"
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
	return nil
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
