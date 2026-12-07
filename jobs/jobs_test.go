package jobs

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/smxgit/tenon/data"
)

type nameOnly struct{ data.Dialect }

func (nameOnly) Name() string { return "sqlite" }

func testQueue(t *testing.T) *Queue {
	t.Helper()
	q, err := NewQueue(data.New(nil, nameOnly{}), DefaultConfig(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return q
}

type args struct{ N int }

func TestDefineNames(t *testing.T) {
	q := testQueue(t)
	Define(q, "ok-name_1", func(context.Context, args) error { return nil })
	for _, name := range []string{"", "Bad Name", strings.Repeat("a", 65), "ok-name_1"} {
		func() {
			defer func() {
				r := recover()
				if r == nil {
					t.Errorf("Define(%q) did not panic", name)
				} else if msg, _ := r.(string); !strings.Contains(msg, "jobs:") {
					t.Errorf("Define(%q) panicked with %v", name, r)
				}
			}()
			Define(q, name, func(context.Context, args) error { return nil })
		}()
	}
}

func TestNewQueueConfig(t *testing.T) {
	db := data.New(nil, nameOnly{})
	log := slog.New(slog.DiscardHandler)
	c := DefaultConfig()
	c.Timezone = "Mars/Base"
	if _, err := NewQueue(db, c, log); err == nil || !strings.Contains(err.Error(), "jobs.timezone") {
		t.Errorf("bad zone: %v", err)
	}
	c = DefaultConfig()
	c.Queues = map[string]int{"x": 0}
	if _, err := NewQueue(db, c, log); err == nil || !strings.Contains(err.Error(), "jobs.queues.x") {
		t.Errorf("zero workers: %v", err)
	}
	q, err := NewQueue(db, Config{Enabled: true}, log)
	if err != nil {
		t.Fatal(err)
	}
	if q.cfg.Queues["default"] != 10 || q.cfg.Poll.Seconds() != 1 || q.cfg.MaxAttempts != 10 || q.cfg.Timeout.Minutes() != 5 {
		t.Errorf("defaults not applied: %+v", q.cfg)
	}
}

func TestScheduleBadSpec(t *testing.T) {
	q := testQueue(t)
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), "nightly") {
			t.Errorf("panic %v, want one naming the schedule", r)
		}
	}()
	Schedule(q, "nightly", "61 * * * *", func(context.Context) error { return nil })
}
