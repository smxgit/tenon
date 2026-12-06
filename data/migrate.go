package data

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MigrateVar is the environment variable that asks an application to run
// its migrations instead of serving: up, down, down:N or status. tenon
// migrate sets it; a deployment can too, with the application's binary.
const MigrateVar = "TENON_MIGRATE"

// Migration is one versioned change of the schema.
type Migration struct {
	Version int64
	Name    string
	// Up and Down are the SQL scripts, for the dialect of the database;
	// Down is empty when there is no .down.sql file.
	Up, Down string
	// File is the name of the up file.
	File string
}

// MigrationState is a migration and whether it was applied.
type MigrationState struct {
	Migration
	Applied   bool
	AppliedAt time.Time
}

var migrationFile = regexp.MustCompile(`^(\d+)_([a-z0-9_]+)(?:\.([a-z]+))?\.(up|down)\.sql$`)

// Migrations reads the migrations of fsys for the dialect named dialect:
// files 0001_create_notes.up.sql and 0001_create_notes.down.sql, in the
// root of fsys. A file 0001_create_notes.pg.up.sql replaces the common one
// for PostgreSQL only. A .sql file named otherwise is refused, so that a
// misnamed migration is not skipped in silence; other files are ignored.
func Migrations(fsys fs.FS, dialect string) ([]Migration, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("data: migrations: %w", err)
	}
	type key struct {
		version int64
		down    bool
	}
	type file struct {
		name, text, dialect string
	}
	byVersion := map[int64]*Migration{}
	files := map[key]file{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue // a README, a .keep: only SQL files are migrations
		}
		m := migrationFile.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("data: migrations: %s: want NNNN_name[.dialect].up.sql or .down.sql", e.Name())
		}
		if m[3] != "" && !slices.Contains([]string{"pg", "mysql", "sqlite"}, m[3]) {
			return nil, fmt.Errorf("data: migrations: %s: unknown database %q (pg, mysql, sqlite)", e.Name(), m[3])
		}
		if m[3] != "" && m[3] != dialect {
			continue
		}
		v, err := strconv.ParseInt(m[1], 10, 64)
		if err != nil || v <= 0 {
			return nil, fmt.Errorf("data: migrations: %s: bad version", e.Name())
		}
		b, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, fmt.Errorf("data: migrations: %w", err)
		}
		mg := byVersion[v]
		if mg == nil {
			mg = &Migration{Version: v, Name: m[2]}
			byVersion[v] = mg
		} else if mg.Name != m[2] {
			return nil, fmt.Errorf("data: migrations: version %d is both %s and %s", v, mg.Name, m[2])
		}
		k := key{v, m[4] == "down"}
		if prev, ok := files[k]; ok && prev.dialect == m[3] {
			return nil, fmt.Errorf("data: migrations: %s and %s", prev.name, e.Name())
		} else if ok && prev.dialect != "" {
			continue // the dialect's file wins
		}
		files[k] = file{e.Name(), string(b), m[3]}
	}
	out := make([]Migration, 0, len(byVersion))
	for _, v := range slices.Sorted(maps.Keys(byVersion)) {
		mg := byVersion[v]
		up, ok := files[key{v, false}]
		if !ok {
			return nil, fmt.Errorf("data: migrations: version %d (%s) has no up file", v, mg.Name)
		}
		mg.Up, mg.File = up.text, up.name
		mg.Down = files[key{v, true}].text
		out = append(out, *mg)
	}
	return out, nil
}

func checksum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

const migrationsTable = `CREATE TABLE IF NOT EXISTS tenon_migrations (
	version BIGINT NOT NULL PRIMARY KEY,
	name VARCHAR(255) NOT NULL,
	checksum CHAR(64) NOT NULL,
	applied_at VARCHAR(40) NOT NULL
)`

type applied struct {
	name, checksum string
	at             time.Time
}

// migrator holds the migration lock on one connection.
type migrator struct {
	db   *DB
	conn *sql.Conn
	all  []Migration
	done map[int64]applied
}

// withLock runs f holding the migration lock, with the applied versions
// read once the lock is held.
func (db *DB) withLock(ctx context.Context, fsys fs.FS, f func(m *migrator) error) error {
	all, err := Migrations(fsys, db.dialect.Name())
	if err != nil {
		return err
	}
	conn, err := db.sql.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	unlock, err := db.dialect.Lock(ctx, conn)
	if err != nil {
		return fmt.Errorf("data: migration lock: %w", err)
	}
	defer func() { _ = unlock() }()
	if _, err := conn.ExecContext(ctx, migrationsTable); err != nil {
		return fmt.Errorf("data: tenon_migrations: %w", err)
	}
	m := &migrator{db: db, conn: conn, all: all, done: map[int64]applied{}}
	rows, err := conn.QueryContext(ctx, "SELECT version, name, checksum, applied_at FROM tenon_migrations")
	if err != nil {
		return err
	}
	for rows.Next() {
		var v int64
		var a applied
		var at string
		if err := rows.Scan(&v, &a.name, &a.checksum, &at); err != nil {
			rows.Close()
			return err
		}
		a.at, _ = time.Parse(time.RFC3339Nano, at)
		m.done[v] = a
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return f(m)
}

// check refuses a history that the files no longer describe: an applied
// migration that changed or disappeared, a pending one older than the
// last applied.
func (m *migrator) check() error {
	files := map[int64]Migration{}
	var last int64
	for v := range m.done {
		last = max(last, v)
	}
	for _, mg := range m.all {
		files[mg.Version] = mg
		a, ok := m.done[mg.Version]
		switch {
		case ok && a.checksum != checksum(mg.Up):
			return fmt.Errorf("data: migration %s changed after it was applied: write a new migration instead", mg.File)
		case !ok && mg.Version < last:
			return fmt.Errorf("data: migration %s is older than the last applied (%d): renumber it", mg.File, last)
		}
	}
	for v, a := range m.done {
		if _, ok := files[v]; !ok {
			return fmt.Errorf("data: applied migration %d (%s) has no file", v, a.name)
		}
	}
	return nil
}

// run executes a script statement by statement in a transaction, then
// records the change. MySQL commits DDL statements at once: a failure in
// the middle of a migration leaves the statements before it applied.
func (m *migrator) run(ctx context.Context, mg Migration, script string, wantApplied bool, record func(tx *sql.Tx) error) (bool, error) {
	tx, err := m.conn.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	// Read again in the transaction: where the lock is weak (SQLite has
	// none across processes, only serialized write transactions), another
	// instance may have run the migration since.
	var n int
	if err := tx.QueryRowContext(ctx, m.db.query("SELECT COUNT(*) FROM tenon_migrations WHERE version = ?"), mg.Version).Scan(&n); err != nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("data: migration %s: %w", mg.File, err)
	}
	if (n > 0) != wantApplied {
		return false, tx.Rollback()
	}
	for _, stmt := range m.db.lex.split(script) {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			_ = tx.Rollback()
			return false, fmt.Errorf("data: migration %s: %w\n%s", mg.File, err, stmt)
		}
	}
	if err := record(tx); err != nil {
		_ = tx.Rollback()
		return false, fmt.Errorf("data: migration %s: %w", mg.File, err)
	}
	return true, tx.Commit()
}

// Migrate applies the pending migrations of fsys, in order, holding the
// database's migration lock so that instances starting together apply
// each migration once. It returns the migrations it applied.
func (db *DB) Migrate(ctx context.Context, fsys fs.FS) ([]Migration, error) {
	var done []Migration
	err := db.withLock(ctx, fsys, func(m *migrator) error {
		if err := m.check(); err != nil {
			return err
		}
		for _, mg := range m.all {
			if _, ok := m.done[mg.Version]; ok {
				continue
			}
			ran, err := m.run(ctx, mg, mg.Up, false, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, db.query("INSERT INTO tenon_migrations (version, name, checksum, applied_at) VALUES (?, ?, ?, ?)"),
					mg.Version, mg.Name, checksum(mg.Up), time.Now().UTC().Format(time.RFC3339Nano))
				return err
			})
			if err != nil {
				return err
			}
			if ran {
				done = append(done, mg)
			}
		}
		return nil
	})
	return done, err
}

// MigrateDown reverts the last n applied migrations with their down
// scripts, newest first, and returns them.
func (db *DB) MigrateDown(ctx context.Context, fsys fs.FS, n int) ([]Migration, error) {
	var done []Migration
	err := db.withLock(ctx, fsys, func(m *migrator) error {
		if err := m.check(); err != nil {
			return err
		}
		for _, mg := range slices.Backward(m.all) {
			if len(done) == n {
				break
			}
			if _, ok := m.done[mg.Version]; !ok {
				continue
			}
			if mg.Down == "" {
				return fmt.Errorf("data: migration %s has no down file", mg.File)
			}
			ran, err := m.run(ctx, mg, mg.Down, true, func(tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, db.query("DELETE FROM tenon_migrations WHERE version = ?"), mg.Version)
				return err
			})
			if err != nil {
				return err
			}
			if ran {
				done = append(done, mg)
			}
		}
		return nil
	})
	return done, err
}

// MigrationStatus lists the migrations of fsys and whether each was
// applied. It fails as Migrate would on a history the files contradict.
func (db *DB) MigrationStatus(ctx context.Context, fsys fs.FS) ([]MigrationState, error) {
	var out []MigrationState
	err := db.withLock(ctx, fsys, func(m *migrator) error {
		for _, mg := range m.all {
			a, ok := m.done[mg.Version]
			out = append(out, MigrationState{Migration: mg, Applied: ok, AppliedAt: a.at})
		}
		return m.check()
	})
	return out, err
}
