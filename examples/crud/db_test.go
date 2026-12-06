package main

import (
	"os"
	"testing"

	"github.com/smxgit/tenon/starters/mysql"
	"github.com/smxgit/tenon/starters/pg"
	"github.com/smxgit/tenon/starters/sqlite"
)

// testDatabase returns the URL of an empty database for one test, on the
// database TENON_TEST_DB names: sqlite (the default), pg or mysql, whose
// servers come from TENON_TEST_PG_URL and TENON_TEST_MYSQL_URL (see
// compose.yaml at the root of the repository). The same tests pass on
// all three:
//
//	for db in sqlite pg mysql; do TENON_TEST_DB=$db go test ./...; done
func testDatabase(t *testing.T) string {
	t.Helper()
	switch db := os.Getenv("TENON_TEST_DB"); db {
	case "", "sqlite":
		return sqlite.TempDatabase(t)
	case "pg":
		return pg.TempDatabase(t, server(t, "TENON_TEST_PG_URL"))
	case "mysql":
		return mysql.TempDatabase(t, server(t, "TENON_TEST_MYSQL_URL"))
	default:
		t.Fatalf("TENON_TEST_DB=%q: want sqlite, pg or mysql", db)
		return ""
	}
}

func server(t *testing.T, env string) string {
	t.Helper()
	u := os.Getenv(env)
	if u == "" {
		t.Fatalf("%s is not set", env)
	}
	return u
}
