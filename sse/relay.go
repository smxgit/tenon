package sse

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/data"
)

// RelayConfig is the part of the sse section that sse.Relay reads.
type RelayConfig struct {
	// PollInterval is how often an instance reads the events of the
	// others: the most they wait for an event of another instance.
	PollInterval time.Duration `cfg:"poll-interval" default:"1s"`
	// Retention is how long an event stays in tenon_events; at least 1m.
	Retention time.Duration `cfg:"retention" default:"1m"`
}

func (c RelayConfig) check() error {
	switch {
	case c.PollInterval <= 0:
		return fmt.Errorf("sse.poll-interval: %v must be positive", c.PollInterval)
	case c.Retention < time.Minute:
		return fmt.Errorf("sse.retention: %v must be at least 1m", c.Retention)
	}
	return nil
}

// pageSize is the most rows one query of the poller reads.
const pageSize = 1000

// purgeEvery is how often an instance deletes the rows past retention.
const purgeEvery = time.Minute

// Relay returns the module that carries the events of the hub between
// the instances of the application, through db, its database:
//
//	db := a.Database(pg.Driver())
//	a.Install(sse.Module())
//	a.Install(sse.Relay(db))
//
// Hub.Publish then inserts a row in tenon_events, in the transaction of
// its context if there is one, and delivers on this instance once it
// commits; every instance reads the rows of the others every
// sse.poll-interval. The table comes from the migration tenon add
// sse-relay creates. It does not replay: an instance that starts sends
// the events published from then on.
func Relay(db *data.DB) tenon.Module { return relayModule{db} }

type relayModule struct{ db *data.DB }

// Install binds sse.poll-interval and sse.retention and adds the relay.
func (m relayModule) Install(a *tenon.App) error {
	h, err := hubOf(a)
	if err != nil {
		return err
	}
	c, err := config.BindErr[RelayConfig](a.Config(), "sse")
	if err != nil {
		return err
	}
	r, err := NewRelay(m.db, h, c, a.Logger())
	if err != nil {
		return err
	}
	a.Add("sse-relay", relayComponent{r, h})
	return nil
}

// relayComponent starts the relay once the database is up.
type relayComponent struct {
	r *DBRelay
	h *Hub
}

func (c relayComponent) Start(ctx context.Context) error {
	if !c.h.linked {
		return errors.New("sse.Relay needs sse.Module(): a.Install(sse.Module())")
	}
	return c.r.Start(ctx)
}

func (c relayComponent) Stop(ctx context.Context) error        { return c.r.Stop(ctx) }
func (c relayComponent) CheckHealth(ctx context.Context) error { return c.r.CheckHealth(ctx) }

// NewHub returns a hub on its own, for a test or a program without
// tenon.App; an application installs sse.Module() instead.
func NewHub(c Config, log *slog.Logger) (*Hub, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	return newHub(c, log), nil
}

// DBRelay is the Transport of sse.Relay, through tenon_events. The module
// creates, starts and stops it; NewRelay is for tests and programs
// without tenon.App.
type DBRelay struct {
	db      *data.DB
	cfg     RelayConfig
	log     *slog.Logger
	origin  string
	receive func(topic string, e Event)

	cancel context.CancelFunc
	done   chan struct{}

	mu  sync.Mutex
	err error // of the last poll
}

// NewRelay returns the relay of h through db, set as h's transport.
func NewRelay(db *data.DB, h *Hub, c RelayConfig, log *slog.Logger) (*DBRelay, error) {
	if err := c.check(); err != nil {
		return nil, err
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	b := make([]byte, 16)
	rand.Read(b)
	r := &DBRelay{db: db, cfg: c, log: log, origin: hex.EncodeToString(b)}
	r.receive = h.SetTransport(r)
	return r, nil
}

// Publish inserts e in tenon_events, in the transaction of ctx if there is
// one, and calls deliver once it commits.
func (r *DBRelay) Publish(ctx context.Context, topic string, e Event, deliver func()) error {
	if _, err := r.db.Exec(ctx, "INSERT INTO tenon_events (topic, name, data, origin, created_at) VALUES (?, ?, ?, ?, ?)",
		topic, e.Name, e.Data, r.origin, time.Now().UnixMilli()); err != nil {
		return err
	}
	r.db.AfterCommit(ctx, deliver)
	return nil
}

// Start checks the table, deletes the rows past retention, and starts
// reading the events of the other instances, from the latest row.
func (r *DBRelay) Start(ctx context.Context) error {
	var low int64
	if err := r.db.QueryRow(ctx, "SELECT COALESCE(MAX(id), 0) FROM tenon_events").Scan(&low); err != nil {
		return fmt.Errorf("sse: tenon_events is missing: run the migrations (tenon add sse-relay created them): %w", err)
	}
	if err := r.purge(ctx); err != nil {
		return err
	}
	loop, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.cancel, r.done = cancel, make(chan struct{})
	go r.run(loop, newCursor(low))
	return nil
}

// Stop ends the reading, and waits for it until ctx is done.
func (r *DBRelay) Stop(ctx context.Context) error {
	if r.cancel == nil {
		return nil
	}
	r.cancel()
	select {
	case <-r.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// CheckHealth reports the error of the last read of tenon_events.
func (r *DBRelay) CheckHealth(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.err
}

func (r *DBRelay) run(ctx context.Context, cur *cursor) {
	defer close(r.done)
	tick := time.NewTicker(r.cfg.PollInterval)
	defer tick.Stop()
	purged := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		err := r.poll(ctx, cur)
		if err == nil && time.Since(purged) >= purgeEvery {
			err, purged = r.purge(ctx), time.Now()
		}
		if ctx.Err() != nil {
			return
		}
		r.mu.Lock()
		was := r.err
		r.err = err
		r.mu.Unlock()
		switch {
		case err != nil && was == nil:
			r.log.Warn("sse: cannot read the events of other instances", "error", err)
		case err == nil && was != nil:
			r.log.Info("sse: reading the events of other instances again")
		}
	}
}

// poll delivers the rows of other instances that cur has not seen, a page
// at a time.
func (r *DBRelay) poll(ctx context.Context, cur *cursor) error {
	type row struct {
		id                        int64
		topic, name, data, origin string
	}
	after := cur.low
	for {
		rows, err := r.db.Query(ctx, "SELECT id, topic, name, data, origin FROM tenon_events WHERE id > ? ORDER BY id LIMIT ?", after, pageSize)
		if err != nil {
			return err
		}
		var page []row
		for rows.Next() {
			var w row
			if err := rows.Scan(&w.id, &w.topic, &w.name, &w.data, &w.origin); err != nil {
				rows.Close()
				return err
			}
			page = append(page, w)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		ids := make([]int64, len(page))
		for i, w := range page {
			ids[i] = w.id
		}
		for i, fresh := range cur.add(ids, time.Now()) {
			if w := page[i]; fresh && w.origin != r.origin {
				r.receive(w.topic, Event{Name: w.name, Data: w.data})
			}
		}
		if len(page) < pageSize {
			return nil
		}
		after = page[len(page)-1].id
	}
}

// purge deletes the rows past retention.
func (r *DBRelay) purge(ctx context.Context) error {
	_, err := r.db.Exec(ctx, "DELETE FROM tenon_events WHERE created_at < ?", time.Now().Add(-r.cfg.Retention).UnixMilli())
	return err
}
