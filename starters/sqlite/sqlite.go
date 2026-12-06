// Package sqlite is the SQLite starter of Tenon: the pure Go driver
// modernc.org/sqlite (no cgo, cross-compilation keeps working) with the
// dialect package data needs.
//
//	db := a.Database(sqlite.Driver())
//
// with, in the configuration, datasource.url: sqlite:notes.db (a path
// relative to the working directory, or sqlite:/var/lib/app/notes.db).
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/smxgit/tenon/data"
	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Driver returns the SQLite driver, for datasource URLs sqlite:path.
func Driver() data.Driver {
	return data.Driver{Schemes: []string{"sqlite"}, Dialect: Dialect, Open: Open}
}

// Dialect is the dialect of SQLite.
var Dialect data.Dialect = dialect{}

// defaults are the connection settings applied unless the URL sets them:
// foreign keys enforced, WAL journal (readers do not block the writer),
// a busy timeout instead of immediate SQLITE_BUSY errors, and write
// transactions that take the write lock when they begin, so that two
// transactions never deadlock on lock upgrades.
var defaults = [][2]string{
	{"_foreign_keys", "1"},
	{"_journal_mode", "WAL"},
	{"_busy_timeout", "10000"},
	{"_txlock", "immediate"},
}

// DSN turns a datasource URL, sqlite:path?params, into the DSN of the
// driver, with the defaults above.
func DSN(rawURL string) (string, error) {
	rest, ok := strings.CutPrefix(rawURL, "sqlite:")
	if !ok {
		return "", fmt.Errorf("sqlite: datasource url %q: want sqlite:path", rawURL)
	}
	rest = strings.TrimPrefix(rest, "//") // sqlite:///abs/path and sqlite://rel
	path, query, _ := strings.Cut(rest, "?")
	if path == "" || path == ":memory:" {
		return "", errors.New("sqlite: datasource url: a file path is required (an in-memory database is not shared by the pool's connections)")
	}
	params, err := url.ParseQuery(query)
	if err != nil {
		return "", fmt.Errorf("sqlite: datasource url: %w", err)
	}
	for _, d := range defaults {
		if !params.Has(d[0]) {
			params.Set(d[0], d[1])
		}
	}
	return "file:" + path + "?" + params.Encode(), nil
}

// Open opens a pool for a datasource URL.
func Open(rawURL string) (*sql.DB, error) {
	dsn, err := DSN(rawURL)
	if err != nil {
		return nil, err
	}
	return sql.Open("sqlite", dsn)
}

type dialect struct{}

func (dialect) Name() string                  { return "sqlite" }
func (dialect) Placeholder() data.Placeholder { return data.Question }

// Lock has nothing to take across processes: SQLite serializes write
// transactions (immediate by default here), and data.Migrate checks each
// version again inside the transaction that applies it.
func (dialect) Lock(context.Context, *sql.Conn) (func() error, error) {
	return func() error { return nil }, nil
}

func code(err error) int {
	var e *sqlite.Error
	if errors.As(err, &e) {
		return e.Code()
	}
	return -1
}

// Retryable reports a busy or locked database.
func (dialect) Retryable(err error) bool {
	c := code(err) & 0xff
	return c == sqlite3.SQLITE_BUSY || c == sqlite3.SQLITE_LOCKED
}

// Unique reports a UNIQUE or PRIMARY KEY violation.
func (dialect) Unique(err error) bool {
	c := code(err)
	return c == sqlite3.SQLITE_CONSTRAINT_UNIQUE || c == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY
}
