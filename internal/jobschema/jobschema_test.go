package jobschema

import (
	"strings"
	"testing"
)

func TestStatements(t *testing.T) {
	for _, d := range []string{"pg", "mysql", "sqlite"} {
		st := Statements(d, true)
		if len(st) != 4 || !strings.HasPrefix(st[0], "CREATE TABLE tenon_jobs") || strings.Contains(strings.Join(st, ""), "--") {
			t.Errorf("%s: %q", d, st)
		}
	}
	if st := Statements("pg", false); len(st) != 2 || st[1] != "DROP TABLE IF EXISTS tenon_jobs" {
		t.Errorf("down: %q", st)
	}
	if len(Files()) != 4 {
		t.Error("files")
	}
}
