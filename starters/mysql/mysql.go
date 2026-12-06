// Package mysql is the MySQL starter of Tenon: the go-sql-driver/mysql
// driver with the dialect package data needs.
//
//	db := a.Database(mysql.Driver())
//
// with, in the configuration, datasource.url: mysql://user@host:3306/app
// (the password from a secret file or TENON_DATASOURCE_URL). Query
// parameters are those of the driver's DSN (tls=true, timeout=5s...).
package mysql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	driver "github.com/go-sql-driver/mysql"
	"github.com/smxgit/tenon/data"
)

// Driver returns the MySQL driver, for datasource URLs mysql://.
func Driver() data.Driver {
	return data.Driver{Schemes: []string{"mysql"}, Dialect: Dialect, Open: Open}
}

// Dialect is the dialect of MySQL.
var Dialect data.Dialect = dialect{}

// Config turns a datasource URL into the driver's configuration: times
// read as time.Time in UTC, as data writes them, and the rows an UPDATE
// matched counted as affected (clientFoundRows), as on the other
// databases, so that an update that changes nothing is not a missing row.
func Config(rawURL string) (*driver.Config, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "mysql" || u.Host == "" {
		return nil, errors.New("mysql: datasource url: want mysql://user:password@host:port/database")
	}
	cfg := driver.NewConfig()
	cfg.User = u.User.Username()
	cfg.Passwd, _ = u.User.Password()
	cfg.Net, cfg.Addr = "tcp", u.Host
	if u.Port() == "" {
		cfg.Addr = net.JoinHostPort(u.Hostname(), "3306")
	}
	cfg.DBName = strings.TrimPrefix(u.Path, "/")
	cfg.ParseTime, cfg.Loc, cfg.ClientFoundRows = true, time.UTC, true
	if u.RawQuery != "" {
		// The driver parses its own options; credentials stay out of
		// the string it may quote in errors.
		opts, err := driver.ParseDSN("/?" + u.RawQuery)
		if err != nil {
			return nil, fmt.Errorf("mysql: datasource url parameters: %w", err)
		}
		opts.User, opts.Passwd, opts.Net, opts.Addr, opts.DBName = cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName
		if !u.Query().Has("parseTime") {
			opts.ParseTime = true
		}
		if !u.Query().Has("loc") {
			opts.Loc = time.UTC
		}
		if !u.Query().Has("clientFoundRows") {
			opts.ClientFoundRows = true
		}
		cfg = opts
	}
	return cfg, nil
}

// Open opens a pool for a datasource URL.
func Open(rawURL string) (*sql.DB, error) {
	cfg, err := Config(rawURL)
	if err != nil {
		return nil, err
	}
	c, err := driver.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(c), nil
}

type dialect struct{}

func (dialect) Name() string                  { return "mysql" }
func (dialect) Placeholder() data.Placeholder { return data.Question }

// Lock takes a named lock, server-wide in MySQL, so its name carries the
// database.
func (dialect) Lock(ctx context.Context, conn *sql.Conn) (func() error, error) {
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(CONCAT('tenon_migrations.', DATABASE()), 3600)").Scan(&got); err != nil {
		return nil, err
	}
	if got.Int64 != 1 {
		return nil, errors.New("mysql: the migration lock was not granted within an hour")
	}
	return func() error {
		_, err := conn.ExecContext(context.WithoutCancel(ctx), "SELECT RELEASE_LOCK(CONCAT('tenon_migrations.', DATABASE()))")
		return err
	}, nil
}

func number(err error) uint16 {
	var e *driver.MySQLError
	if errors.As(err, &e) {
		return e.Number
	}
	return 0
}

// Retryable reports a deadlock (1213) or a lock wait timeout (1205).
func (dialect) Retryable(err error) bool {
	n := number(err)
	return n == 1213 || n == 1205
}

// Unique reports a duplicate entry (1062).
func (dialect) Unique(err error) bool { return number(err) == 1062 }
