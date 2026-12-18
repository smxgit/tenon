package mysql

import (
	"os"
	"testing"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/data/datatest"
	"github.com/smxgit/tenon/jobs/jobstest"
	"github.com/smxgit/tenon/sse/ssetest"
)

// TestConformance runs on the server of TENON_TEST_MYSQL_URL, in a database
// of its own; see compose.yaml at the root of the repository.
func TestConformance(t *testing.T) {
	server := os.Getenv("TENON_TEST_MYSQL_URL")
	if server == "" {
		t.Skip("TENON_TEST_MYSQL_URL is not set")
	}
	db, err := Open(TempDatabase(t, server))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	datatest.Run(t, data.New(db, Dialect))
	t.Run("Jobs", func(t *testing.T) { jobstest.Run(t, data.New(db, Dialect)) })
	t.Run("SSE", func(t *testing.T) { ssetest.Run(t, data.New(db, Dialect)) })
}

func TestConfig(t *testing.T) {
	cfg, err := Config("mysql://app:p%40ss%2Fw@db.internal/notes?tls=skip-verify&timeout=5s")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.User != "app" || cfg.Passwd != "p@ss/w" || cfg.Addr != "db.internal:3306" || cfg.DBName != "notes" ||
		!cfg.ParseTime || !cfg.ClientFoundRows || cfg.Loc.String() != "UTC" || cfg.TLSConfig != "skip-verify" || cfg.Timeout.Seconds() != 5 {
		t.Errorf("config = %+v", cfg)
	}
	for _, bad := range []string{"postgres://x/y", "mysql:///x", "mysql://h/db?timeout=nope"} {
		if _, err := Config(bad); err == nil {
			t.Errorf("Config(%q) accepted", bad)
		}
	}
}
