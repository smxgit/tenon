package pg

import (
	"os"
	"testing"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/data/datatest"
	"github.com/smxgit/tenon/jobs/jobstest"
	"github.com/smxgit/tenon/sse/ssetest"
)

// TestConformance runs on the server of TENON_TEST_PG_URL, in a database
// of its own; see compose.yaml at the root of the repository.
func TestConformance(t *testing.T) {
	server := os.Getenv("TENON_TEST_PG_URL")
	if server == "" {
		t.Skip("TENON_TEST_PG_URL is not set")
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
