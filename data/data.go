// Package data runs SQL on database/sql: queries written once with ?
// placeholders for every supported database, transactions carried by the
// context and replayed on serialization conflicts, scan helpers and
// versioned migrations. There is no ORM: SQL is written by hand.
//
// The drivers come from the starters (starters/pg, starters/mysql,
// starters/sqlite), each a [Driver] with its [Dialect]; tenon.App.Database
// opens the configured one.
package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"sync"
	"time"
	"uuid"
)

// Placeholder is how a database numbers query parameters.
type Placeholder int

const (
	// Question marks: MySQL, SQLite.
	Question Placeholder = iota
	// Dollar numbers ($1, $2): PostgreSQL.
	Dollar
)

// Dialect is what differs between databases, as far as data needs it.
// The SQL starters implement it.
type Dialect interface {
	// Name is the short name of the database: "pg", "mysql" or "sqlite".
	// Migration files for one database only carry it: 0002_x.pg.up.sql.
	Name() string
	// Placeholder is the parameter syntax queries are rewritten to.
	Placeholder() Placeholder
	// Lock takes the migration lock of the database on conn, waiting for
	// another instance to release it, and returns its release.
	Lock(ctx context.Context, conn *sql.Conn) (unlock func() error, err error)
	// Retryable reports an error after which the whole transaction can be
	// run again: a serialization failure, a deadlock, a busy database.
	Retryable(err error) bool
	// Unique reports the violation of a unique constraint.
	Unique(err error) bool
}

// Driver is a database/sql driver with its dialect, as a starter provides
// it.
type Driver struct {
	// Schemes are the URL schemes of the datasource URLs it opens, such as
	// "postgres" and "postgresql".
	Schemes []string
	Dialect Dialect
	// Open opens a pool for the datasource URL.
	Open func(url string) (*sql.DB, error)
}

// ErrNotFound is returned by [One] when the query returns no row. It is
// sql.ErrNoRows, so that both errors.Is tests work.
var ErrNotFound = sql.ErrNoRows

// DB is a pool of connections to one database.
type DB struct {
	sql     *sql.DB
	dialect Dialect
	lex     lexer
	cache   sync.Map // query -> rebound query
	cached  int
	cacheMu sync.Mutex
	// maxRetries bounds how many times Tx runs again a transaction that
	// failed with a retryable error.
	maxRetries int
}

// New wraps a pool opened for the given dialect.
func New(db *sql.DB, d Dialect) *DB {
	return &DB{sql: db, dialect: d, lex: lexerFor(d), maxRetries: 5}
}

func lexerFor(d Dialect) lexer {
	switch d.Name() {
	case "mysql":
		return lexer{mysql: true}
	case "pg":
		return lexer{postgres: true}
	}
	return lexer{}
}

// SQL returns the underlying pool, for what this package does not cover.
// Queries sent through it are not rewritten and ignore the transaction of
// the context.
func (db *DB) SQL() *sql.DB { return db.sql }

// Dialect returns the dialect of the database.
func (db *DB) Dialect() Dialect { return db.dialect }

// CheckHealth pings the database; it takes part in /readyz.
func (db *DB) CheckHealth(ctx context.Context) error { return db.sql.PingContext(ctx) }

// Close closes the pool.
func (db *DB) Close() error { return db.sql.Close() }

// maxCached bounds the cache of rewritten queries: queries are usually
// constants, but one built at run time must not grow it without end.
const maxCached = 4096

// query rewrites q for the database.
func (db *DB) query(q string) string {
	if db.dialect.Placeholder() != Dollar {
		return q
	}
	if r, ok := db.cache.Load(q); ok {
		return r.(string)
	}
	r := db.lex.rebind(q)
	db.cacheMu.Lock()
	if db.cached < maxCached {
		db.cached++
		db.cache.Store(q, r)
	}
	db.cacheMu.Unlock()
	return r
}

// args sends uuid.UUID as text and time.Time in UTC, so that every
// database stores the same whatever its driver does, and turns the
// integers, floats and pointers that database/sql would convert by
// reflection into the values it takes as they are. (database/sql scans
// text into *uuid.UUID by itself.)
func args(in []any) []any {
	out := in
	for i, a := range in {
		var c any
		switch v := a.(type) {
		case uuid.UUID:
			c = v.String()
		case *uuid.UUID:
			if v != nil {
				c = v.String()
			}
		case time.Time:
			c = v.UTC()
		// The kinds database/sql would convert by reflection.
		case int:
			c = int64(v)
		case int32:
			c = int64(v)
		case int16:
			c = int64(v)
		case int8:
			c = int64(v)
		case uint32:
			c = int64(v)
		case uint16:
			c = int64(v)
		case uint8:
			c = int64(v)
		case float32:
			c = float64(v)
		case *string:
			if v != nil {
				c = *v
			}
		case *int64:
			if v != nil {
				c = *v
			}
		case *bool:
			if v != nil {
				c = *v
			}
		case *float64:
			if v != nil {
				c = *v
			}
		case *time.Time:
			if v != nil {
				c = v.UTC()
			}
		default:
			continue
		}
		if &out[0] == &in[0] {
			out = slices.Clone(in) // the caller's slice stays as it was
		}
		out[i] = c
	}
	return out
}

// querier is what *sql.DB, *sql.Tx and *sql.Conn have in common.
type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type txKey struct{ db *DB }

// txState is the transaction a context carries, with the functions to run
// once it commits.
type txState struct {
	tx    *sql.Tx
	after []func()
}

func (db *DB) txOf(ctx context.Context) *txState {
	st, _ := ctx.Value(txKey{db}).(*txState)
	return st
}

// on returns the transaction of ctx for this database, or the pool.
func (db *DB) on(ctx context.Context) querier {
	if st := db.txOf(ctx); st != nil {
		return st.tx
	}
	return db.sql
}

// AfterCommit runs fn once the transaction of ctx commits, and never if it
// rolls back; with no transaction in ctx, it runs fn now. A transaction
// that Tx runs again runs the functions of its last attempt only.
func (db *DB) AfterCommit(ctx context.Context, fn func()) {
	st := db.txOf(ctx)
	if st == nil {
		fn()
		return
	}
	st.after = append(st.after, fn)
}

// Exec runs a statement, in the transaction of ctx if there is one.
func (db *DB) Exec(ctx context.Context, query string, a ...any) (sql.Result, error) {
	return db.on(ctx).ExecContext(ctx, db.query(query), args(a)...)
}

// Query runs a query, in the transaction of ctx if there is one.
func (db *DB) Query(ctx context.Context, query string, a ...any) (*Rows, error) {
	rows, err := db.on(ctx).QueryContext(ctx, db.query(query), args(a)...)
	if err != nil {
		return nil, err
	}
	return &Rows{rows}, nil
}

// QueryRow runs a query that returns at most one row, in the transaction
// of ctx if there is one.
func (db *DB) QueryRow(ctx context.Context, query string, a ...any) *RowOne {
	return &RowOne{db.on(ctx).QueryRowContext(ctx, db.query(query), args(a)...)}
}

// InTx reports whether ctx carries a transaction of db.
func (db *DB) InTx(ctx context.Context) bool {
	return db.txOf(ctx) != nil
}

// Tx runs fn in a transaction: the queries db runs with the context fn
// receives belong to it. It commits when fn returns nil and rolls back
// when fn returns an error or panics. Called within a transaction, it
// joins it. A transaction that fails with a retryable error (a
// serialization conflict, a deadlock) is run again, from the start, after
// a short random delay: fn must not have effects outside the database.
func (db *DB) Tx(ctx context.Context, fn func(ctx context.Context) error) error {
	if db.InTx(ctx) {
		return fn(ctx)
	}
	for attempt := 0; ; attempt++ {
		err := db.tx(ctx, fn)
		if err == nil || attempt >= db.maxRetries || !db.dialect.Retryable(err) || ctx.Err() != nil {
			return err
		}
		// Exponential backoff with full jitter, from 2ms.
		d := time.Duration(rand.Int64N(int64(2*time.Millisecond) << attempt))
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return err
		case <-t.C:
		}
	}
}

func (db *DB) tx(ctx context.Context, fn func(ctx context.Context) error) (err error) {
	tx, err := db.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	done := false
	defer func() {
		if !done {
			_ = tx.Rollback() // a panic: undo, then let it go on
		}
	}()
	st := &txState{tx: tx}
	if err := fn(context.WithValue(ctx, txKey{db}, st)); err != nil {
		done = true
		if rb := tx.Rollback(); rb != nil && !errors.Is(rb, sql.ErrTxDone) {
			return errors.Join(err, fmt.Errorf("data: rollback: %w", rb))
		}
		return err
	}
	done = true
	if err := tx.Commit(); err != nil {
		return err
	}
	for _, f := range st.after {
		f()
	}
	return nil
}

// Row is a row to scan: *sql.Row or *sql.Rows.
type Row interface {
	Scan(dest ...any) error
}

// One runs a query and scans its first row with scan; it returns
// ErrNotFound when there is none.
//
//	n, err := data.One(ctx, db, scanNote, "SELECT id, title FROM notes WHERE id = ?", id)
func One[T any](ctx context.Context, db *DB, scan func(Row, *T) error, query string, a ...any) (T, error) {
	var v T
	if err := scan(db.QueryRow(ctx, query, a...), &v); err != nil {
		return v, err
	}
	return v, nil
}

// All runs a query and scans every row with scan.
func All[T any](ctx context.Context, db *DB, scan func(Row, *T) error, query string, a ...any) ([]T, error) {
	rows, err := db.Query(ctx, query, a...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var v T
		if err := scan(rows, &v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
