package jobs_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/jobs"
)

// hung is a database that never answers: every statement waits for its
// context.
type hung struct{}

func (hung) Open(string) (driver.Conn, error) { return hungConn{}, nil }

type hungConn struct{}

func (hungConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("hung: no prepare") }
func (hungConn) Close() error                        { return nil }
func (hungConn) Begin() (driver.Tx, error)           { return nil, errors.New("hung: use BeginTx") }
func (hungConn) BeginTx(ctx context.Context, _ driver.TxOptions) (driver.Tx, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (hungConn) QueryContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Rows, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (hungConn) ExecContext(ctx context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

type hungDialect struct{}

func (hungDialect) Name() string                  { return "sqlite" }
func (hungDialect) Placeholder() data.Placeholder { return data.Question }
func (hungDialect) Retryable(error) bool          { return false }
func (hungDialect) Unique(error) bool             { return false }
func (hungDialect) Lock(context.Context, *sql.Conn) (func() error, error) {
	return func() error { return nil }, nil
}

func init() { sql.Register("jobs-hung", hung{}) }

// TestStopUnreachableDatabase: Stop returns by its deadline while the
// fetch and maintenance loops wait on a database that does not answer.
func TestStopUnreachableDatabase(t *testing.T) {
	pool, err := sql.Open("jobs-hung", "")
	if err != nil {
		t.Fatal(err)
	}
	q, err := jobs.NewQueue(data.New(pool, hungDialect{}), jobs.DefaultConfig(), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	jobs.Define(q, "any", func(context.Context, struct{}) error { return nil })
	if err := q.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond) // the loops are waiting on the database
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan struct{})
	go func() { q.Stop(ctx); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop did not return 2s after its 50ms deadline")
	}
}
