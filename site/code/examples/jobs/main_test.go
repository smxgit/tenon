package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/jobs"
	"github.com/smxgit/tenon/site/code/sitetest"
)

const js = "application/json"

// #region start
// start runs the shop with its workers off: the test runs the jobs with
// Drain, at the moment it chooses.
func start(t *testing.T) (string, *jobs.Queue) {
	t.Helper()
	*outbox = Outbox{}
	var q *jobs.Queue
	app, err := sitetest.Launch(t, func(a *tenon.App) error {
		if err := wire(a); err != nil {
			return err
		}
		q = a.Need[*jobs.Queue]()
		return nil
	}, sitetest.Options{Assets: assets, Keys: []string{
		"datasource.url=sqlite:" + filepath.Join(t.TempDir(), "shop.db"), "jobs.enabled=false"}})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL, q
}

// #endregion start

func list(t *testing.T, q *jobs.Queue, s jobs.State) []jobs.JobInfo {
	l, err := q.List(t.Context(), jobs.Filter{State: s})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// The order's confirmation is queued with it, and sent when the job runs.
func TestEnqueueAndRun(t *testing.T) {
	base, q := start(t)
	if r := sitetest.Send(t, "POST", base+"/orders", js, `{"email":"ada@example.com","quantity":2}`); r.Status != 200 {
		t.Fatalf("order = %d %s", r.Status, r.Body)
	}
	if l := list(t, q, jobs.Queued); len(l) != 1 || l[0].Name != "confirm-order" || l[0].Queue != "mail" || string(l[0].Args) != `{"order_id":1,"email":"ada@example.com"}` {
		t.Fatalf("queued = %+v", l)
	}
	if err := q.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(outbox.sent) != 1 || outbox.sent[0] != "ada@example.com: Order 1 confirmed" || len(list(t, q, jobs.Done)) != 1 {
		t.Errorf("sent %v", outbox.sent)
	}
}

// A refused order rolls back its job too.
func TestRolledBack(t *testing.T) {
	base, q := start(t)
	if r := sitetest.Send(t, "POST", base+"/orders", js, `{"email":"ada@example.com","quantity":50}`); r.Status != 409 {
		t.Fatalf("order = %d %s", r.Status, r.Body)
	}
	if l := list(t, q, jobs.Queued); len(l) != 0 {
		t.Errorf("queued = %+v", l)
	}
}

// A failure retries later, with its error kept; Cancel fails at once.
func TestRetryAndCancel(t *testing.T) {
	base, q := start(t)
	outbox.down = true
	sitetest.Send(t, "POST", base+"/orders", js, `{"email":"ada@example.com","quantity":1}`)
	sitetest.Send(t, "POST", base+"/orders", js, `{"email":"nobody","quantity":1}`)
	if err := q.Drain(t.Context()); err != nil {
		t.Fatal(err)
	}
	queued, failed := list(t, q, jobs.Queued), list(t, q, jobs.Failed)
	if len(queued) != 1 || queued[0].Attempt != 1 || queued[0].LastError != "421 service not available" {
		t.Errorf("queued = %+v", queued)
	}
	if len(failed) != 1 || !strings.Contains(failed[0].LastError, `no valid address: "nobody"`) {
		t.Errorf("failed = %+v", failed)
	}
}

// A second resend while the first waits is refused.
func TestUnique(t *testing.T) {
	base, _ := start(t)
	sitetest.Send(t, "POST", base+"/orders", js, `{"email":"ada@example.com","quantity":1}`)
	first := sitetest.Send(t, "POST", base+"/orders/1/resend", "", "")
	second := sitetest.Send(t, "POST", base+"/orders/1/resend", "", "")
	if first.Status != 204 || second.Status != 409 {
		t.Errorf("first = %d, second = %d %s", first.Status, second.Status, second.Body)
	}
}

// The schedule is known, with its next slot.
func TestSchedule(t *testing.T) {
	_, q := start(t)
	s, err := q.Schedules(t.Context())
	if err != nil || len(s) != 1 || s[0].Name != "purge-carts" || s[0].Spec != "0 3 * * *" || s[0].Timezone != "Europe/Paris" || s[0].Next.IsZero() {
		t.Errorf("schedules = %+v, %v", s, err)
	}
}
