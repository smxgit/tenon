package sseschema

import (
	"strings"
	"testing"
)

func TestStatements(t *testing.T) {
	for _, d := range []string{"pg", "mysql", "sqlite"} {
		st := Statements(d, true)
		if len(st) != 2 || !strings.HasPrefix(st[0], "CREATE TABLE tenon_events") || !strings.Contains(st[1], "(created_at)") {
			t.Errorf("%s: %q", d, st)
		}
	}
	if !strings.Contains(Up("mysql"), "data MEDIUMTEXT") {
		t.Error("mysql: TEXT holds 65 535 bytes, less than an event")
	}
	if st := Statements("pg", false); len(st) != 1 || st[0] != "DROP TABLE IF EXISTS tenon_events" {
		t.Errorf("down: %q", st)
	}
	if len(Files()) != 4 {
		t.Error("files")
	}
}
