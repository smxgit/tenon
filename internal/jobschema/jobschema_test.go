package jobschema

import (
	"strings"
	"testing"
)

func TestStatements(t *testing.T) {
	for _, d := range []string{"pg", "mysql", "sqlite"} {
		st := Statements(d, true)
		if len(st) != 6 || !strings.HasPrefix(st[0], "CREATE TABLE tenon_jobs") || strings.Contains(strings.Join(st, ""), "--") {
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

// The recovery and retention queries filter on state first: each dialect
// has an index for them.
func TestIndexes(t *testing.T) {
	for _, d := range []string{"pg", "mysql", "sqlite"} {
		up := strings.Join(Statements(d, true), "\n")
		for _, want := range []string{"(state, locked_until)", "tenon_jobs (finished_at)"} {
			if !strings.Contains(up, want) {
				t.Errorf("%s: no index on %s", d, want)
			}
		}
	}
}
