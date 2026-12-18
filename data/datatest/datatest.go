// Package datatest is the conformance suite of the SQL starters: each runs
// it against its database, so that an application written with package
// data behaves the same on PostgreSQL, MySQL and SQLite.
package datatest

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
	"uuid"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/security"
)

// Run runs the suite on db, an empty database.
func Run(t *testing.T, db *data.DB) {
	t.Run("Migrate", func(t *testing.T) { testMigrate(t, db) })
	t.Run("Values", func(t *testing.T) { testValues(t, db) })
	t.Run("Tx", func(t *testing.T) { testTx(t, db) })
	t.Run("AfterCommit", func(t *testing.T) { testAfterCommit(t, db) })
	t.Run("Unique", func(t *testing.T) { testUnique(t, db) })
	t.Run("ConcurrentMigrate", func(t *testing.T) { testConcurrentMigrate(t, db) })
	t.Run("Sessions", func(t *testing.T) { runSessions(t, db) })
	t.Run("Repositories", func(t *testing.T) { runRepositories(t, db) })
}

// schema is portable: TEXT and VARCHAR, BIGINT, timestamps as
// TIMESTAMP-like types differ, so they live in per-database variants.
var schema = fstest.MapFS{
	"0001_items.up.sql": {Data: []byte(`
-- items for the suite
CREATE TABLE dt_items (
	id VARCHAR(36) NOT NULL PRIMARY KEY,
	name VARCHAR(100) NOT NULL,
	note TEXT,
	n BIGINT NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX dt_items_name ON dt_items (name);
`)},
	"0001_items.down.sql":      {Data: []byte(`DROP TABLE dt_items;`)},
	"0002_times.up.sql":        {Data: []byte(`CREATE TABLE dt_times (id BIGINT NOT NULL PRIMARY KEY, at TIMESTAMP NOT NULL);`)},
	"0002_times.pg.up.sql":     {Data: []byte(`CREATE TABLE dt_times (id BIGINT NOT NULL PRIMARY KEY, at TIMESTAMPTZ NOT NULL);`)},
	"0002_times.mysql.up.sql":  {Data: []byte(`CREATE TABLE dt_times (id BIGINT NOT NULL PRIMARY KEY, at DATETIME(6) NOT NULL);`)},
	"0002_times.sqlite.up.sql": {Data: []byte(`CREATE TABLE dt_times (id INTEGER NOT NULL PRIMARY KEY, at DATETIME NOT NULL);`)},
	"0002_times.down.sql":      {Data: []byte(`DROP TABLE dt_times;`)},
}

func testMigrate(t *testing.T, db *data.DB) {
	ctx := t.Context()
	done, err := db.Migrate(ctx, schema)
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 2 || done[0].Name != "items" || done[1].Version != 2 {
		t.Fatalf("applied %+v", done)
	}
	if again, err := db.Migrate(ctx, schema); err != nil || len(again) != 0 {
		t.Fatalf("second run applied %v, %v", again, err)
	}
	st, err := db.MigrationStatus(ctx, schema)
	if err != nil || len(st) != 2 || !st[0].Applied || st[1].AppliedAt.IsZero() {
		t.Fatalf("status %+v, %v", st, err)
	}

	changed := cloneFS(schema)
	changed["0001_items.up.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE other (id INT);")}
	if _, err := db.Migrate(ctx, changed); err == nil {
		t.Error("a changed migration was accepted")
	}
	older := cloneFS(schema)
	delete(older, "0002_times.down.sql")
	older["0000_early.up.sql"] = &fstest.MapFile{Data: []byte("SELECT 1;")}
	if _, err := db.Migrate(ctx, older); err == nil {
		t.Error("a pending migration older than the last applied was accepted")
	}

	down, err := db.MigrateDown(ctx, schema, 1)
	if err != nil || len(down) != 1 || down[0].Version != 2 {
		t.Fatalf("down %+v, %v", down, err)
	}
	if again, err := db.Migrate(ctx, schema); err != nil || len(again) != 1 {
		t.Fatalf("up after down: %v, %v", again, err)
	}
	broken := cloneFS(schema)
	broken["0003_broken.up.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE dt_ok (id INT);\nTHIS IS NOT SQL;")}
	if _, err := db.Migrate(ctx, broken); err == nil {
		t.Error("a broken migration succeeded")
	}
	if st, _ := db.MigrationStatus(ctx, broken); len(st) != 3 || st[2].Applied {
		t.Errorf("broken migration recorded: %+v", st)
	}
	if db.Dialect().Name() != "mysql" { // MySQL commits DDL at once
		if _, err := db.Exec(ctx, "SELECT * FROM dt_ok"); err == nil {
			t.Error("the first statement of the broken migration stayed")
		}
	}
	_, _ = db.Exec(ctx, "DROP TABLE dt_ok")
}

func cloneFS(m fstest.MapFS) fstest.MapFS {
	out := fstest.MapFS{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

type item struct {
	ID   uuid.UUID
	Name string
	Note *string
	N    int64
}

func scanItem(r data.Row, it *item) error {
	return r.Scan(&it.ID, &it.Name, &it.Note, &it.N)
}

func testValues(t *testing.T, db *data.DB) {
	ctx := t.Context()
	id := uuid.NewV7()
	note := "it's a ? and a ;"
	if _, err := db.Exec(ctx, "INSERT INTO dt_items (id, name, note, n) VALUES (?, ?, ?, ?)", id, "a?b", &note, int64(-7)); err != nil {
		t.Fatal(err)
	}
	it, err := data.One(ctx, db, scanItem, "SELECT id, name, note, n FROM dt_items WHERE id = ? AND name = '?' OR id = ?", uuid.Nil(), id)
	if err != nil {
		t.Fatal(err)
	}
	if it.ID != id || it.Name != "a?b" || it.Note == nil || *it.Note != note || it.N != -7 {
		t.Errorf("read %+v", it)
	}
	if _, err := data.One(ctx, db, scanItem, "SELECT id, name, note, n FROM dt_items WHERE id = ?", uuid.NewV7()); !errors.Is(err, data.ErrNotFound) {
		t.Errorf("missing row: %v", err)
	}
	all, err := data.All(ctx, db, scanItem, "SELECT id, name, note, n FROM dt_items WHERE name LIKE ?", "zz%")
	if err != nil || all == nil || len(all) != 0 {
		t.Errorf("no rows: %v %v", all, err)
	}

	at := time.Date(2026, 12, 6, 15, 4, 5, 123456000, time.FixedZone("CET", 3600))
	if _, err := db.Exec(ctx, "INSERT INTO dt_times (id, at) VALUES (?, ?)", 1, at); err != nil {
		t.Fatal(err)
	}
	var got time.Time
	if err := db.QueryRow(ctx, "SELECT at FROM dt_times WHERE id = ?", 1).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if !got.Equal(at) {
		t.Errorf("time = %v, want %v", got, at)
	}
}

var errAbort = errors.New("abort")

func count(t *testing.T, ctx context.Context, db *data.DB, name string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(ctx, "SELECT COUNT(*) FROM dt_items WHERE name = ?", name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func insert(ctx context.Context, db *data.DB, name string) error {
	_, err := db.Exec(ctx, "INSERT INTO dt_items (id, name) VALUES (?, ?)", uuid.NewV7(), name)
	return err
}

func testTx(t *testing.T, db *data.DB) {
	ctx := t.Context()
	// Commit.
	if err := db.Tx(ctx, func(ctx context.Context) error {
		if !db.InTx(ctx) {
			t.Error("no transaction in fn")
		}
		return insert(ctx, db, "committed")
	}); err != nil {
		t.Fatal(err)
	}
	// Roll back on error, joined transactions included.
	err := db.Tx(ctx, func(ctx context.Context) error {
		if err := insert(ctx, db, "rolled-back"); err != nil {
			return err
		}
		return db.Tx(ctx, func(ctx context.Context) error {
			if err := insert(ctx, db, "rolled-back-inner"); err != nil {
				return err
			}
			return errAbort
		})
	})
	if !errors.Is(err, errAbort) {
		t.Fatalf("err = %v", err)
	}
	// Roll back on panic.
	func() {
		defer func() { _ = recover() }()
		_ = db.Tx(ctx, func(ctx context.Context) error {
			_ = insert(ctx, db, "panicked")
			panic("boom")
		})
	}()
	if count(t, ctx, db, "committed") != 1 || count(t, ctx, db, "rolled-back") != 0 ||
		count(t, ctx, db, "rolled-back-inner") != 0 || count(t, ctx, db, "panicked") != 0 {
		t.Error("transaction outcomes are wrong")
	}
	// Increments from concurrent transactions are not lost: conflicts are
	// replayed.
	if err := insert(ctx, db, "counter"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error
	for range 8 {
		wg.Go(func() {
			for range 5 {
				err := db.Tx(ctx, func(ctx context.Context) error {
					var n int64
					if err := db.QueryRow(ctx, "SELECT n FROM dt_items WHERE name = ?", "counter").Scan(&n); err != nil {
						return err
					}
					_, err := db.Exec(ctx, "UPDATE dt_items SET n = ? WHERE name = ? AND n = ?", n+1, "counter", n)
					return err
				})
				if err != nil {
					mu.Lock()
					errs = append(errs, err)
					mu.Unlock()
				}
			}
		})
	}
	wg.Wait()
	if len(errs) > 0 {
		t.Errorf("%d transactions failed; first: %v", len(errs), errs[0])
	}
}

func testUnique(t *testing.T, db *data.DB) {
	ctx := t.Context()
	if err := insert(ctx, db, "unique"); err != nil {
		t.Fatal(err)
	}
	err := insert(ctx, db, "unique")
	if err == nil || !db.Dialect().Unique(err) {
		t.Errorf("duplicate: %v, Unique = %v", err, err != nil && db.Dialect().Unique(err))
	}
	if db.Dialect().Unique(errAbort) || db.Dialect().Retryable(errAbort) {
		t.Error("a plain error is classified")
	}
}

// testConcurrentMigrate runs migrations from several goroutines, each on
// its own connection: each applies once.
func testConcurrentMigrate(t *testing.T, db *data.DB) {
	ctx := t.Context()
	more := cloneFS(schema)
	more["0004_more.up.sql"] = &fstest.MapFile{Data: []byte("CREATE TABLE dt_more (id BIGINT NOT NULL PRIMARY KEY);")}
	more["0004_more.down.sql"] = &fstest.MapFile{Data: []byte("DROP TABLE dt_more;")}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var applied []int64
	var errs []error
	for range 4 {
		wg.Go(func() {
			done, err := db.Migrate(ctx, more)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
			}
			for _, m := range done {
				applied = append(applied, m.Version)
			}
		})
	}
	wg.Wait()
	if len(errs) > 0 || !slices.Equal(applied, []int64{4}) {
		t.Errorf("applied %v, errors %v", applied, errs)
	}
	if _, err := db.MigrateDown(ctx, more, 1); err != nil {
		t.Error(err)
	}
}

// runSessions checks security.SQLStore on db.
func runSessions(t *testing.T, db *data.DB) {
	ctx := t.Context()
	s := security.NewSQLStore(db)
	if err := s.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer s.Stop(ctx)
	other := security.NewSQLStore(db) // the table exists: still fine
	if err := other.Start(ctx); err != nil {
		t.Fatal(err)
	}
	_ = other.Stop(ctx)
	key := strings.Repeat("ab", 32)
	if _, err := s.Get(ctx, key); !errors.Is(err, security.ErrNoSession) {
		t.Fatalf("missing: %v", err)
	}
	big := strings.Repeat("x", 64<<10)
	for _, rec := range []string{`{"v":{}}`, `{"v":{}}`, big} {
		if err := s.Set(ctx, key, []byte(rec), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		got, err := s.Get(ctx, key)
		if err != nil || string(got) != rec {
			t.Fatalf("get = %.40q, %v", got, err)
		}
	}
	if err := s.Set(ctx, "old", []byte("{}"), time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "old"); !errors.Is(err, security.ErrNoSession) {
		t.Errorf("expired: %v", err)
	}
	if err := s.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, key); !errors.Is(err, security.ErrNoSession) {
		t.Errorf("deleted: %v", err)
	}
}

// retryDialect reports errRetry as retryable, to make Tx run fn again.
type retryDialect struct{ data.Dialect }

var errRetry = errors.New("datatest: retry")

func (d retryDialect) Retryable(err error) bool {
	return errors.Is(err, errRetry) || d.Dialect.Retryable(err)
}

func testAfterCommit(t *testing.T, db *data.DB) {
	ctx := t.Context()
	ran := 0
	if err := db.Tx(ctx, func(ctx context.Context) error {
		db.AfterCommit(ctx, func() { ran++ })
		// A joined transaction defers to the outer commit.
		if err := db.Tx(ctx, func(ctx context.Context) error {
			db.AfterCommit(ctx, func() { ran++ })
			return nil
		}); err != nil {
			return err
		}
		if ran != 0 {
			t.Errorf("ran %d times before the commit", ran)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if ran != 2 {
		t.Errorf("ran %d times after the commit, want 2", ran)
	}

	ran = 0
	err := db.Tx(ctx, func(ctx context.Context) error {
		db.AfterCommit(ctx, func() { ran++ })
		return errAbort
	})
	if !errors.Is(err, errAbort) || ran != 0 {
		t.Errorf("rolled back: err %v, ran %d times", err, ran)
	}

	// A retried transaction runs the functions of its last attempt only.
	rdb := data.New(db.SQL(), retryDialect{db.Dialect()})
	ran, attempts := 0, 0
	if err := rdb.Tx(ctx, func(ctx context.Context) error {
		attempts++
		rdb.AfterCommit(ctx, func() { ran++ })
		if attempts == 1 {
			return errRetry
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 || ran != 1 {
		t.Errorf("attempts %d, ran %d times, want 2 and 1", attempts, ran)
	}
}
