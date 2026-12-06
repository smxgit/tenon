// Package pg is the PostgreSQL starter of Tenon: the pgx driver through
// database/sql, with the dialect package data needs.
//
//	db := a.Database(pg.Driver())
//
// with, in the configuration, datasource.url:
// postgres://user@host:5432/app?sslmode=verify-full (the password from a
// secret file or TENON_DATASOURCE_URL, never the YAML).
package pg

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/smxgit/tenon/data"
)

// Driver returns the PostgreSQL driver, for datasource URLs postgres://
// and postgresql://, in the form libpq documents.
func Driver() data.Driver {
	return data.Driver{Schemes: []string{"postgres", "postgresql"}, Dialect: Dialect, Open: Open}
}

// Dialect is the dialect of PostgreSQL.
var Dialect data.Dialect = dialect{}

// Open opens a pool for a datasource URL.
func Open(url string) (*sql.DB, error) {
	cfg, err := pgxConfig(url)
	if err != nil {
		return nil, err
	}
	return stdlib.OpenDB(*cfg), nil
}

type dialect struct{}

func (dialect) Name() string                  { return "pg" }
func (dialect) Placeholder() data.Placeholder { return data.Dollar }

// lockKey is the advisory lock of migrations, "tenon" in ASCII. Advisory
// locks belong to one database: applications sharing a server do not wait
// for each other.
const lockKey = 0x74656e6f6e

// Lock takes a session advisory lock, held until unlock or the end of the
// connection.
func (dialect) Lock(ctx context.Context, conn *sql.Conn) (func() error, error) {
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", int64(lockKey)); err != nil {
		return nil, err
	}
	return func() error {
		_, err := conn.ExecContext(context.WithoutCancel(ctx), "SELECT pg_advisory_unlock($1)", int64(lockKey))
		return err
	}, nil
}

func code(err error) string {
	var e *pgconn.PgError
	if errors.As(err, &e) {
		return e.Code
	}
	return ""
}

// Retryable reports a serialization failure (40001) or a deadlock (40P01).
func (dialect) Retryable(err error) bool {
	c := code(err)
	return c == "40001" || c == "40P01"
}

// Unique reports a unique violation (23505).
func (dialect) Unique(err error) bool { return code(err) == "23505" }
