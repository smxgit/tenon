package sqlite

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/data/datatest"
	"github.com/smxgit/tenon/jobs/jobstest"
	"github.com/smxgit/tenon/sse/ssetest"
)

func TestConformance(t *testing.T) {
	db, err := Open(TempDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	datatest.Run(t, data.New(db, Dialect))
	t.Run("Jobs", func(t *testing.T) { jobstest.Run(t, data.New(db, Dialect)) })
	t.Run("SSE", func(t *testing.T) { ssetest.Run(t, data.New(db, Dialect)) })
}

func TestDSN(t *testing.T) {
	for in, want := range map[string]string{
		"sqlite:notes.db":                     "file:notes.db?_busy_timeout=10000&_foreign_keys=1&_journal_mode=WAL&_txlock=immediate",
		"sqlite:///var/lib/a.db":              "file:/var/lib/a.db?",
		"sqlite:a.db?_busy_timeout=1&cache=x": "_busy_timeout=1&",
	} {
		got, err := DSN(in)
		if err != nil || !strings.Contains(got, want) {
			t.Errorf("DSN(%q) = %q, %v; want %q in it", in, got, err, want)
		}
	}
	for _, bad := range []string{"postgres://x", "sqlite:", "sqlite::memory:"} {
		if _, err := DSN(bad); err == nil {
			t.Errorf("DSN(%q) accepted", bad)
		}
	}
}
