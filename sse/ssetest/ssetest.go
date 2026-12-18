// Package ssetest is the database suite of the sse relay: each database
// starter runs it on its own database.
package ssetest

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/internal/sseschema"
	"github.com/smxgit/tenon/sse"
	"github.com/smxgit/tenon/web"
)

// Run runs the suite on db. Each test creates the table and drops it when
// it ends.
func Run(t *testing.T, db *data.DB) {
	for _, c := range []struct {
		name string
		fn   func(*testing.T, *data.DB)
	}{
		{"Check", testCheck},
		{"TwoInstances", testTwoInstances},
		{"Rollback", testRollback},
		{"CommitDelivers", testCommitDelivers},
		{"LateCommit", testLateCommit},
		{"NoReplay", testNoReplay},
		{"Retention", testRetention},
		{"Burst", testBurst},
		{"BadRow", testBadRow},
		{"PollError", testPollError},
		{"IDsStartOver", testIDsStartOver},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.name != "Check" {
				up(t, db)
			}
			c.fn(t, db)
		})
	}
}

func exec(t *testing.T, db *data.DB, stmts []string) {
	t.Helper()
	for _, s := range stmts {
		//tenon:allow sql-concat constant schema statements of sseschema
		if _, err := db.Exec(context.Background(), s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
}

// up creates the table and drops it when the test ends.
func up(t *testing.T, db *data.DB) {
	t.Helper()
	exec(t, db, sseschema.Statements(db.Dialect().Name(), false)) // left over by a failed run
	exec(t, db, sseschema.Statements(db.Dialect().Name(), true))
	t.Cleanup(func() { exec(t, db, sseschema.Statements(db.Dialect().Name(), false)) })
}

// instance is one application instance: a hub, its relay, and a server
// for its streams.
type instance struct {
	hub   *sse.Hub
	relay *sse.DBRelay
	srv   *httptest.Server
}

func newInstance(t *testing.T, db *data.DB) *instance {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	hub, err := sse.NewHub(sse.Config{KeepAlive: 15 * time.Second, MaxStreams: 100, MaxAge: 5 * time.Minute}, log)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := sse.NewRelay(db, hub, sse.RelayConfig{PollInterval: 20 * time.Millisecond, Retention: time.Minute}, log)
	if err != nil {
		t.Fatal(err)
	}
	r := web.NewRouter(web.RouterOptions{Logger: log})
	r.GET("/events", func(ctx context.Context, _ web.NoInput) (web.View, error) { return hub.Subscribe(ctx, "orders") }, web.Public())
	in := &instance{hub: hub, relay: relay, srv: httptest.NewServer(r)}
	t.Cleanup(in.srv.Close)
	return in
}

func (in *instance) start(t *testing.T) {
	t.Helper()
	if err := in.relay.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { in.relay.Stop(context.Background()) })
}

// stream is a client of an instance's stream of "orders".
type stream struct{ frames chan string }

func (in *instance) subscribe(t *testing.T) *stream {
	t.Helper()
	resp, err := http.Get(in.srv.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	s := &stream{frames: make(chan string, 10000)}
	go func() {
		defer close(s.frames)
		br := bufio.NewReader(resp.Body)
		var f strings.Builder
		for {
			line, err := br.ReadString('\n')
			if err != nil {
				return
			}
			if line != "\n" {
				f.WriteString(line)
				continue
			}
			if !strings.HasPrefix(f.String(), ":") {
				s.frames <- f.String()
			}
			f.Reset()
		}
	}()
	time.Sleep(50 * time.Millisecond) // the stream registers once its headers are sent
	return s
}

// next returns the next event's data, or "" after d.
func (s *stream) next(d time.Duration) string {
	select {
	case f := <-s.frames:
		_, data, _ := strings.Cut(f, "data: ")
		return strings.TrimSuffix(data, "\n")
	case <-time.After(d):
		return ""
	}
}

func signal(n any) sse.Event { return sse.Event{Name: "changed", Data: fmt.Sprint(n)} }

func testCheck(t *testing.T, db *data.DB) {
	exec(t, db, sseschema.Statements(db.Dialect().Name(), false))
	err := newInstance(t, db).relay.Start(context.Background())
	if err == nil || !strings.Contains(err.Error(), "tenon add sse-relay") {
		t.Fatalf("err = %v", err)
	}
}

func testTwoInstances(t *testing.T, db *data.DB) {
	a, b := newInstance(t, db), newInstance(t, db)
	a.start(t)
	b.start(t)
	sa, sb := a.subscribe(t), b.subscribe(t)
	if err := a.hub.Publish(context.Background(), "orders", signal(1)); err != nil {
		t.Fatal(err)
	}
	if got := sa.next(time.Second); got != "1" {
		t.Errorf("A: %q", got)
	}
	if got := sb.next(time.Second); got != "1" {
		t.Errorf("B: %q", got)
	}
	if got := sa.next(200 * time.Millisecond); got != "" {
		t.Errorf("A got its own event twice: %q", got)
	}
}

func testRollback(t *testing.T, db *data.DB) {
	a, b := newInstance(t, db), newInstance(t, db)
	a.start(t)
	b.start(t)
	sa, sb := a.subscribe(t), b.subscribe(t)
	err := db.Tx(context.Background(), func(ctx context.Context) error {
		if err := a.hub.Publish(ctx, "orders", signal(1)); err != nil {
			return err
		}
		return errors.New("rollback")
	})
	if err == nil {
		t.Fatal("no rollback")
	}
	if got, got2 := sa.next(300*time.Millisecond), sb.next(time.Millisecond); got != "" || got2 != "" {
		t.Errorf("rolled back event delivered: A %q, B %q", got, got2)
	}
}

func testCommitDelivers(t *testing.T, db *data.DB) {
	a, b := newInstance(t, db), newInstance(t, db)
	a.start(t)
	b.start(t)
	sa, sb := a.subscribe(t), b.subscribe(t)
	err := db.Tx(context.Background(), func(ctx context.Context) error {
		if err := a.hub.Publish(ctx, "orders", signal(1)); err != nil {
			return err
		}
		if got, got2 := sa.next(200*time.Millisecond), sb.next(time.Millisecond); got != "" || got2 != "" {
			t.Errorf("delivered before the commit: A %q, B %q", got, got2)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, got2 := sa.next(time.Second), sb.next(time.Second); got != "1" || got2 != "1" {
		t.Errorf("after the commit: A %q, B %q", got, got2)
	}
}

func testLateCommit(t *testing.T, db *data.DB) {
	if db.Dialect().Name() == "sqlite" {
		t.Skip("sqlite runs one write transaction at a time")
	}
	a, b := newInstance(t, db), newInstance(t, db)
	a.start(t)
	b.start(t)
	sb := b.subscribe(t)
	inserted, commit, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		done <- db.Tx(context.Background(), func(ctx context.Context) error {
			if err := a.hub.Publish(ctx, "orders", signal("first")); err != nil {
				return err
			}
			close(inserted)
			<-commit
			return nil
		})
	}()
	<-inserted
	if err := a.hub.Publish(context.Background(), "orders", signal("second")); err != nil {
		t.Fatal(err)
	}
	if got := sb.next(time.Second); got != "second" {
		t.Fatalf("B: %q", got)
	}
	close(commit)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := sb.next(time.Second); got != "first" {
		t.Errorf("the event of the transaction that committed late: %q", got)
	}
}

func testNoReplay(t *testing.T, db *data.DB) {
	a := newInstance(t, db)
	a.start(t)
	if err := a.hub.Publish(context.Background(), "orders", signal("old")); err != nil {
		t.Fatal(err)
	}
	b := newInstance(t, db)
	b.start(t)
	sb := b.subscribe(t)
	if got := sb.next(300 * time.Millisecond); got != "" {
		t.Errorf("replayed: %q", got)
	}
}

func testRetention(t *testing.T, db *data.DB) {
	old := time.Now().Add(-2 * time.Minute).UnixMilli()
	if _, err := db.Exec(context.Background(), "INSERT INTO tenon_events (topic, name, data, origin, created_at) VALUES (?, ?, ?, ?, ?)",
		"orders", "changed", "1", "elsewhere", old); err != nil {
		t.Fatal(err)
	}
	newInstance(t, db).start(t)
	var n int
	if err := db.QueryRow(context.Background(), "SELECT COUNT(*) FROM tenon_events").Scan(&n); err != nil || n != 0 {
		t.Errorf("rows left: %d, %v", n, err)
	}
}

// A burst overflows a stream's buffer by design; the relay keeps up and
// the next stream gets what follows.
func testBurst(t *testing.T, db *data.DB) {
	a, b := newInstance(t, db), newInstance(t, db)
	a.start(t)
	b.start(t)
	start := time.Now()
	for i := range 5000 {
		if err := a.hub.Publish(context.Background(), "orders", signal(i)); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(300 * time.Millisecond) // B reads the burst
	sb := b.subscribe(t)
	if err := a.hub.Publish(context.Background(), "orders", signal("last")); err != nil {
		t.Fatal(err)
	}
	if got := sb.next(2 * time.Second); got != "last" {
		t.Errorf("after the burst: %q (took %v)", got, time.Since(start))
	}
}

func testBadRow(t *testing.T, db *data.DB) {
	a, b := newInstance(t, db), newInstance(t, db)
	a.start(t)
	b.start(t)
	sb := b.subscribe(t)
	for _, row := range [][]any{
		{"Bad Topic", "changed", "1"},
		{"orders", "a\nb", "1"},
		{"orders", "changed", strings.Repeat("a", 64<<10+1)},
	} {
		if _, err := db.Exec(context.Background(), "INSERT INTO tenon_events (topic, name, data, origin, created_at) VALUES (?, ?, ?, ?, ?)",
			row[0], row[1], row[2], "elsewhere", time.Now().UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.hub.Publish(context.Background(), "orders", signal("valid")); err != nil {
		t.Fatal(err)
	}
	if got := sb.next(time.Second); got != "valid" {
		t.Errorf("B: %q", got)
	}
}

func testPollError(t *testing.T, db *data.DB) {
	a := newInstance(t, db)
	a.start(t)
	exec(t, db, sseschema.Statements(db.Dialect().Name(), false))
	healthy := func(want bool) {
		t.Helper()
		for range 100 {
			if (a.relay.CheckHealth(context.Background()) == nil) == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("healthy = %v after 1s", !want)
	}
	healthy(false)
	exec(t, db, sseschema.Statements(db.Dialect().Name(), true))
	healthy(true)
}

// After the table is dropped and created again, its ids start over: the
// instances still deliver.
func testIDsStartOver(t *testing.T, db *data.DB) {
	a, b := newInstance(t, db), newInstance(t, db)
	a.start(t)
	b.start(t)
	sb := b.subscribe(t)
	for i := range 3 {
		if err := a.hub.Publish(context.Background(), "orders", signal(i)); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 {
		sb.next(time.Second)
	}
	exec(t, db, sseschema.Statements(db.Dialect().Name(), false))
	exec(t, db, sseschema.Statements(db.Dialect().Name(), true))
	if err := a.hub.Publish(context.Background(), "orders", signal("after")); err != nil {
		t.Fatal(err)
	}
	if got := sb.next(2 * time.Second); got != "after" {
		t.Errorf("after the ids started over: %q", got)
	}
}
