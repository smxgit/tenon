package tenon

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/smxgit/tenon/data"
)

// pingDriver is a database/sql driver whose connections only ping.
type pingDriver struct{ pings, closes *atomic.Int32 }

func (d pingDriver) Open(string) (driver.Conn, error) { return pingConn(d), nil }

type pingConn pingDriver

func (c pingConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("no SQL here") }
func (c pingConn) Close() error                        { c.closes.Add(1); return nil }
func (c pingConn) Begin() (driver.Tx, error)           { return nil, errors.New("no SQL here") }
func (c pingConn) Ping(context.Context) error          { c.pings.Add(1); return nil }

type fakeDialect struct{}

func (fakeDialect) Name() string                  { return "fake" }
func (fakeDialect) Placeholder() data.Placeholder { return data.Question }
func (fakeDialect) Lock(context.Context, *sql.Conn) (func() error, error) {
	return func() error { return nil }, nil
}
func (fakeDialect) Retryable(error) bool { return false }
func (fakeDialect) Unique(error) bool    { return false }

func fakeDriver(pings, closes *atomic.Int32) data.Driver {
	return data.Driver{Schemes: []string{"fake"}, Dialect: fakeDialect{}, Open: func(url string) (*sql.DB, error) {
		return sql.OpenDB(connector{pingDriver{pings, closes}}), nil
	}}
}

type connector struct{ d pingDriver }

func (c connector) Connect(context.Context) (driver.Conn, error) { return c.d.Open("") }
func (c connector) Driver() driver.Driver                        { return c.d }

func TestDatabase(t *testing.T) {
	var pings, closes atomic.Int32
	ctx, cancel := context.WithCancel(t.Context())
	addrs, onListen := listenHook()
	done := make(chan error, 1)
	var got *data.DB
	go func() {
		done <- RunContext(ctx, func(a *App) error {
			db := a.Database(fakeDriver(&pings, &closes))
			if a.Need[*data.DB]() != db {
				t.Error("not provided")
			}
			got = db
			return nil
		}, WithConfig(testConfig(baseYAML, "TENON_DATASOURCE_URL=fake://u:secret@h/db")), WithLogOutput(io.Discard), onListen)
	}()
	<-addrs.app
	mgmt := <-addrs.mgmt
	if code, body := get(t, "http://"+mgmt+"/readyz"); code != 200 || !strings.Contains(body, "datasource") {
		t.Errorf("readyz = %d %s", code, body)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got == nil || pings.Load() < 2 || closes.Load() == 0 {
		t.Errorf("pings %d, closes %d", pings.Load(), closes.Load())
	}
}

func TestDatabaseErrors(t *testing.T) {
	var n atomic.Int32
	for _, tc := range []struct{ env, want string }{
		{"", "datasource.url"},
		{"TENON_DATASOURCE_URL=mysql://u:hunter2@h/db", `no driver for the scheme "mysql"`},
		{"TENON_MIGRATE=up", "TENON_MIGRATE: the application sets no migrations"},
	} {
		env := []string{tc.env}
		if strings.HasPrefix(tc.env, "TENON_MIGRATE") {
			env = append(env, "TENON_DATASOURCE_URL=fake://h/db")
		}
		err := RunContext(t.Context(), func(a *App) error {
			a.Database(fakeDriver(&n, &n))
			return nil
		}, WithConfig(testConfig(baseYAML, env...)), WithLogOutput(io.Discard))
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", tc.env, err)
		}
	}
}

// A missing datasource.url is the error, not the Migrations call that
// follows Database in every generated application.
func TestDatabaseMissingURLWithMigrations(t *testing.T) {
	var n atomic.Int32
	err := RunContext(t.Context(), func(a *App) error {
		a.Database(fakeDriver(&n, &n))
		a.Migrations(fstest.MapFS{})
		return nil
	}, WithConfig(testConfig(baseYAML)), WithLogOutput(io.Discard))
	if err == nil || !strings.Contains(err.Error(), "datasource.url") || strings.Contains(err.Error(), "call Database first") {
		t.Errorf("err = %v", err)
	}
}
