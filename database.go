package tenon

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/data"
)

// datasourceConfig is the "datasource" section.
type datasourceConfig struct {
	// URL locates the database: postgres://..., mysql://..., sqlite:path.
	// It usually holds a password: give it from a secret file or the
	// environment (TENON_DATASOURCE_URL), not from the YAML.
	URL config.Secret[string] `cfg:"url" validate:"required"`
	// Pool settings.
	MaxOpenConns    int           `cfg:"max-open-conns" default:"10"`
	MaxIdleConns    int           `cfg:"max-idle-conns" default:"10"`
	ConnMaxLifetime time.Duration `cfg:"conn-max-lifetime" default:"30m"`
	ConnMaxIdleTime time.Duration `cfg:"conn-max-idle-time" default:"5m"`
}

// dataConfig is the "data" section.
type dataConfig struct {
	// MigrateOnStart applies pending migrations when the application
	// starts, before it serves. Off by default: migrations are a
	// deployment step (tenon migrate up, TENON_MIGRATE=up).
	MigrateOnStart bool `cfg:"migrate-on-start"`
}

// database is the component of the database: it pings at start, migrates
// when asked to, and closes the pool at stop.
type database struct {
	db         *data.DB
	migrations fs.FS
	migrate    bool
	app        *App
}

func (d *database) Start(ctx context.Context) error {
	if err := d.db.CheckHealth(ctx); err != nil {
		return fmt.Errorf("database unreachable: %w", err)
	}
	if !d.migrate || d.migrations == nil {
		return nil
	}
	done, err := d.db.Migrate(ctx, d.migrations)
	for _, m := range done {
		d.app.log.Info("migration applied", "version", m.Version, "name", m.Name)
	}
	return err
}

func (d *database) Stop(context.Context) error { return d.db.Close() }

func (d *database) CheckHealth(ctx context.Context) error { return d.db.CheckHealth(ctx) }

// Database opens the database of the "datasource" configuration section
// with the driver among drivers that handles the scheme of its URL, and
// registers it as the component "datasource": checked at start and by
// /readyz, closed at stop. It is also provided to Need[*data.DB].
//
//	db := a.Database(pg.Driver())
//	db := a.Database(pg.Driver(), mysql.Driver(), sqlite.Driver()) // chosen by the URL
//
// The pool opens no connection here: a database that is down fails the
// start, not the wiring.
func (a *App) Database(drivers ...data.Driver) *data.DB {
	if a.db != nil {
		panic("tenon: Database called twice")
	}
	ds := config.Bind[datasourceConfig](a.cfg, "datasource")
	dc := config.Bind[dataConfig](a.cfg, "data")
	raw := ds.URL.Value()
	scheme, _, _ := strings.Cut(raw, ":")
	var drv *data.Driver
	for i := range drivers {
		if slices.Contains(drivers[i].Schemes, strings.ToLower(scheme)) {
			drv = &drivers[i]
			break
		}
	}
	if raw == "" {
		// config.Bind recorded the missing key; startup stops after wiring,
		// with that error. The placeholder lets Migrations and the rest of
		// the wiring run until then.
		db := new(data.DB)
		a.db = &database{db: db, app: a}
		return db
	}
	if drv == nil {
		var known []string
		for _, d := range drivers {
			known = append(known, d.Schemes...)
		}
		panic(fmt.Sprintf("datasource.url: no driver for the scheme %q (have %s): add its starter", scheme, strings.Join(known, ", ")))
	}
	pool, err := drv.Open(raw)
	if err != nil {
		panic(fmt.Sprintf("datasource.url: %v", redact(err, raw)))
	}
	pool.SetMaxOpenConns(ds.MaxOpenConns)
	pool.SetMaxIdleConns(ds.MaxIdleConns)
	pool.SetConnMaxLifetime(ds.ConnMaxLifetime)
	pool.SetConnMaxIdleTime(ds.ConnMaxIdleTime)
	db := data.New(pool, drv.Dialect)
	a.db = &database{db: db, migrate: dc.MigrateOnStart, app: a}
	a.Add("datasource", a.db)
	a.Provide(db)
	return db
}

// redact removes the password of url from an error message.
func redact(err error, raw string) string {
	msg := err.Error()
	if u, perr := url.Parse(raw); perr == nil && u.User != nil {
		if p, ok := u.User.Password(); ok && p != "" {
			msg = strings.ReplaceAll(msg, p, "******")
		}
	}
	return msg
}

// Migrations sets the migrations of the database: the root of fsys holds
// files 0001_name.up.sql and 0001_name.down.sql (see [data.Migrations]).
//
//	//go:embed migrations
//	var migrations embed.FS
//	sub, _ := fs.Sub(migrations, "migrations")
//	a.Migrations(sub)
func (a *App) Migrations(fsys fs.FS) {
	if a.db == nil {
		panic("tenon: Migrations needs the database: call Database first")
	}
	a.db.migrations = fsys
}

// migrate runs what TENON_MIGRATE asks for, up, down, down:N or status,
// and writes the migrations concerned as JSON.
func migrate(ctx context.Context, w io.Writer, what string, d *database) error {
	if d == nil {
		return fmt.Errorf("%s: the application opens no database (a.Database)", data.MigrateVar)
	}
	if d.migrations == nil {
		return fmt.Errorf("%s: the application sets no migrations (a.Migrations)", data.MigrateVar)
	}
	defer d.db.Close()
	type entry struct {
		Version   int64  `json:"version"`
		Name      string `json:"name"`
		Applied   bool   `json:"applied"`
		AppliedAt string `json:"applied_at,omitzero"`
	}
	var out []entry
	var err error
	var done []data.Migration
	switch {
	case what == "up":
		done, err = d.db.Migrate(ctx, d.migrations)
	case what == "down" || strings.HasPrefix(what, "down:"):
		n := 1
		if s, ok := strings.CutPrefix(what, "down:"); ok {
			if n, err = strconv.Atoi(s); err != nil || n < 1 {
				return fmt.Errorf("%s=%q: want down:N with N >= 1", data.MigrateVar, what)
			}
		}
		done, err = d.db.MigrateDown(ctx, d.migrations, n)
	case what == "status":
		var st []data.MigrationState
		st, err = d.db.MigrationStatus(ctx, d.migrations)
		for _, m := range st {
			e := entry{Version: m.Version, Name: m.Name, Applied: m.Applied}
			if m.Applied {
				e.AppliedAt = m.AppliedAt.Format(time.RFC3339)
			}
			out = append(out, e)
		}
	default:
		return fmt.Errorf("%s=%q: want up, down, down:N or status", data.MigrateVar, what)
	}
	for _, m := range done {
		out = append(out, entry{Version: m.Version, Name: m.Name, Applied: what == "up"})
	}
	b, jerr := json.Marshal(out)
	if jerr != nil {
		return jerr
	}
	if _, werr := w.Write(append(b, '\n')); werr != nil {
		return werr
	}
	return err
}
