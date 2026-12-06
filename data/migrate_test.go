package data

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestMigrationsFiles(t *testing.T) {
	fsys := fstest.MapFS{
		"0001_users.up.sql":       {Data: []byte("CREATE TABLE users (id INT)")},
		"0001_users.down.sql":     {Data: []byte("DROP TABLE users")},
		"0002_notes.up.sql":       {Data: []byte("CREATE TABLE notes (at TIMESTAMP)")},
		"0002_notes.pg.up.sql":    {Data: []byte("CREATE TABLE notes (at TIMESTAMPTZ)")},
		"README.md":               {Data: []byte("not a migration")},
		".keep":                   {},
		"old/0003_ignored.up.sql": {Data: []byte("in a directory")},
	}
	for dialect, want := range map[string]string{"pg": "TIMESTAMPTZ", "mysql": "TIMESTAMP)", "sqlite": "TIMESTAMP)"} {
		ms, err := Migrations(fsys, dialect)
		if err != nil {
			t.Fatal(err)
		}
		if len(ms) != 2 || ms[0].Name != "users" || !strings.Contains(ms[1].Up, want) {
			t.Errorf("%s: %+v", dialect, ms)
		}
	}
	for name, bad := range map[string]string{"misnamed": "1_Users.up.sql", "dialect": "0001_users.oracle.up.sql", "no direction": "0001_users.sql"} {
		if _, err := Migrations(fstest.MapFS{bad: {Data: []byte("x")}}, "pg"); err == nil {
			t.Errorf("%s: %s accepted", name, bad)
		}
	}
}
