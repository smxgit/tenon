package security

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"github.com/smxgit/tenon/data"
)

// SQLStore keeps sessions in the table tenon_sessions of a database, so
// that several instances share them. It creates the table when it starts
// and deletes expired records every PurgeEvery. Register it with
// tenon.App.SessionStore, which also starts and stops it.
type SQLStore struct {
	db *data.DB
	// PurgeEvery is the period of the deletion of expired records; zero
	// means 10 minutes.
	PurgeEvery time.Duration
	now        func() time.Time
	stop       chan struct{}
	done       sync.WaitGroup
}

// NewSQLStore returns a session store in the database, so that every
// instance of the application sees the same sessions.
func NewSQLStore(db *data.DB) *SQLStore { return &SQLStore{db: db, now: time.Now} }

// sessionsTable holds records up to maxRecord bytes: MEDIUMTEXT in MySQL,
// whose TEXT stops just short of it.
func sessionsTable(dialect string) string {
	text := "TEXT"
	if dialect == "mysql" {
		text = "MEDIUMTEXT"
	}
	return `CREATE TABLE IF NOT EXISTS tenon_sessions (
	id VARCHAR(64) NOT NULL PRIMARY KEY,
	record ` + text + ` NOT NULL,
	expires BIGINT NOT NULL
)`
}

// Start creates the table if needed and starts purging.
func (s *SQLStore) Start(ctx context.Context) error {
	if s.stop != nil {
		return errors.New("security: SQLStore started twice")
	}
	//tenon:allow sql-concat a constant CREATE TABLE per dialect, no value in it
	if _, err := s.db.Exec(ctx, sessionsTable(s.db.Dialect().Name())); err != nil {
		return err
	}
	every := s.PurgeEvery
	if every <= 0 {
		every = 10 * time.Minute
	}
	s.stop = make(chan struct{})
	s.done.Go(func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-s.stop:
				return
			case <-t.C:
				_ = s.Purge(context.Background())
			}
		}
	})
	return nil
}

// Stop stops purging.
func (s *SQLStore) Stop(context.Context) error {
	if s.stop != nil {
		close(s.stop)
		s.done.Wait()
		s.stop = nil
	}
	return nil
}

// Purge deletes the expired records.
func (s *SQLStore) Purge(ctx context.Context) error {
	_, err := s.db.Exec(ctx, "DELETE FROM tenon_sessions WHERE expires <= ?", s.now().Unix())
	return err
}

// Get returns the record of key, or ErrNoSession.
func (s *SQLStore) Get(ctx context.Context, key string) ([]byte, error) {
	var record string
	var expires int64
	err := s.db.QueryRow(ctx, "SELECT record, expires FROM tenon_sessions WHERE id = ?", key).Scan(&record, &expires)
	if errors.Is(err, sql.ErrNoRows) || err == nil && expires <= s.now().Unix() {
		return nil, ErrNoSession
	}
	if err != nil {
		return nil, err
	}
	return []byte(record), nil
}

// Set stores the record of key until expires.
func (s *SQLStore) Set(ctx context.Context, key string, record []byte, expires time.Time) error {
	update := func() (int64, error) {
		res, err := s.db.Exec(ctx, "UPDATE tenon_sessions SET record = ?, expires = ? WHERE id = ?", string(record), expires.Unix(), key)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}
	// MySQL counts only changed rows: 0 may mean an identical record, and
	// the insert then meets the existing row.
	n, err := update()
	if err != nil || n > 0 {
		return err
	}
	_, err = s.db.Exec(ctx, "INSERT INTO tenon_sessions (id, record, expires) VALUES (?, ?, ?)", key, string(record), expires.Unix())
	if err != nil && s.db.Dialect().Unique(err) {
		_, err = update() // written meanwhile, or unchanged
	}
	return err
}

// Delete removes key.
func (s *SQLStore) Delete(ctx context.Context, key string) error {
	_, err := s.db.Exec(ctx, "DELETE FROM tenon_sessions WHERE id = ?", key)
	return err
}
