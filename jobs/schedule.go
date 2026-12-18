package jobs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/smxgit/tenon/data"
)

// ScheduleInfo describes a schedule.
type ScheduleInfo struct {
	Name, Spec, Timezone string
	// Next is the next slot; Last the last one enqueued, zero if none.
	Next, Last time.Time
}

// Schedule records the job name, run by fn at each slot of spec in the
// zone jobs.timezone. spec is a 5-field cron spec (minute, hour, day of
// month, month, day of week, with *, lists, ranges, steps and English
// names), @hourly, @daily, @weekly, @monthly, or "@every <duration>" of at
// least a minute. Each slot runs once across all instances. A new
// schedule starts with the next slot; after a time with no instance up,
// only the latest missed slot runs. It panics, as Define does, on a bad
// name or spec.
func Schedule(q *Queue, name, spec string, fn func(context.Context) error, opts ...Option) {
	sp, err := parseSpec(spec)
	if err != nil {
		panic(fmt.Sprintf("jobs: schedule %s: %v", name, err))
	}
	def := q.define(name, opts)
	def.sched, def.specText = &sp, spec
	def.run = func(ctx context.Context, _ []byte) error { return fn(ctx) }
}

// schedules returns the scheduled definitions, by name.
func (q *Queue) schedules() []*definition {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []*definition
	for _, d := range q.defs {
		if d.sched != nil {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b *definition) int {
		if a.name < b.name {
			return -1
		}
		if a.name > b.name {
			return 1
		}
		return 0
	})
	return out
}

// Tick enqueues the slots of the schedules that are due at now. Start
// calls it at each poll; an application's tests may call it with the time
// they need.
func (q *Queue) Tick(ctx context.Context, now time.Time) error {
	for _, def := range q.schedules() {
		slot := def.sched.prev(now, q.loc)
		if slot.IsZero() {
			continue
		}
		q.mu.Lock()
		seen := q.seen[def.name]
		q.mu.Unlock()
		if seen.Equal(slot) {
			continue
		}
		if err := q.tickOne(ctx, def, slot); err != nil {
			return fmt.Errorf("jobs: schedule %s: %w", def.name, err)
		}
		q.mu.Lock()
		q.seen[def.name] = slot
		q.mu.Unlock()
	}
	return nil
}

// tickOne enqueues slot for def, if no instance did: the instance whose
// update moves last_slot forward inserts the job.
func (q *Queue) tickOne(ctx context.Context, def *definition, slot time.Time) error {
	verb, suffix := q.ignore()
	// A new schedule starts at its current slot, which does not run.
	//tenon:allow sql-concat the dialect's constant INSERT IGNORE form, values are placeholders
	if _, err := q.db.Exec(ctx, verb+" tenon_schedules (name, last_slot) VALUES (?, ?)"+suffix, def.name, ms(slot)); err != nil {
		return err
	}
	return q.db.Tx(ctx, func(ctx context.Context) error {
		res, err := q.db.Exec(ctx, "UPDATE tenon_schedules SET last_slot = ? WHERE name = ? AND last_slot < ?", ms(slot), def.name, ms(slot))
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		err = q.insert(ctx, def, []byte("{}"), enqueue{at: slot, key: "schedule:" + def.name + ":" + slot.Format(time.RFC3339)})
		if errors.Is(err, ErrDuplicate) {
			return nil
		}
		return err
	})
}

// Schedules describes the schedules, by name.
func (q *Queue) Schedules(ctx context.Context) ([]ScheduleInfo, error) {
	var out []ScheduleInfo
	now := time.Now()
	for _, def := range q.schedules() {
		si := ScheduleInfo{Name: def.name, Spec: def.specText, Timezone: q.loc.String(), Next: def.sched.next(now, q.loc)}
		var last int64
		err := q.db.QueryRow(ctx, "SELECT last_slot FROM tenon_schedules WHERE name = ?", def.name).Scan(&last)
		switch {
		case err == nil:
			si.Last = fromMS(last)
		case !errors.Is(err, data.ErrNotFound):
			return nil, err
		}
		out = append(out, si)
	}
	return out, nil
}

// RunSchedule enqueues the job of the schedule name now, once, outside
// its slots: last_slot does not move.
func (q *Queue) RunSchedule(ctx context.Context, name string) error {
	q.mu.Lock()
	def := q.defs[name]
	q.mu.Unlock()
	if def == nil || def.sched == nil {
		return fmt.Errorf("jobs: no schedule %s: %w", name, data.ErrNotFound)
	}
	return q.insert(ctx, def, []byte("{}"), enqueue{})
}
