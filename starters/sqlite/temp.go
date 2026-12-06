package sqlite

import (
	"path/filepath"
	"testing"
)

// TempDatabase returns the URL of a new SQLite database in a directory
// removed when the test ends.
func TempDatabase(t testing.TB) string {
	t.Helper()
	return "sqlite:" + filepath.Join(t.TempDir(), "test.db")
}
