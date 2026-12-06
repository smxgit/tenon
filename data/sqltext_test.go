package data

import (
	"slices"
	"strings"
	"testing"
)

var pg = lexer{postgres: true}
var my = lexer{mysql: true}

func TestRebind(t *testing.T) {
	for in, want := range map[string]string{
		"SELECT 1":                                  "SELECT 1",
		"SELECT * FROM t WHERE a = ? AND b = ?":     "SELECT * FROM t WHERE a = $1 AND b = $2",
		"SELECT '?', \"?\", ? -- ?\n, ?":            "SELECT '?', \"?\", $1 -- ?\n, $2",
		"SELECT 'it''s ?', ?":                       "SELECT 'it''s ?', $1",
		"SELECT /* ? */ ?":                          "SELECT /* ? */ $1",
		"SELECT data ?? 'k', ?":                     "SELECT data ? 'k', $1",
		"SELECT $$ ? $$, $tag$ ? $tag$, ?":          "SELECT $$ ? $$, $tag$ ? $tag$, $1",
		"SELECT $1, ?":                              "SELECT $1, $1",
		"SELECT 'unterminated ?":                    "SELECT 'unterminated ?",
		"INSERT INTO t VALUES (?, ?, ?), (?, ?, ?)": "INSERT INTO t VALUES ($1, $2, $3), ($4, $5, $6)",
	} {
		if got := pg.rebind(in); got != want {
			t.Errorf("rebind(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplit(t *testing.T) {
	script := `
-- the notes
CREATE TABLE notes (id TEXT PRIMARY KEY, title TEXT DEFAULT 'a;b');
/* index; */ CREATE INDEX notes_title ON notes (title);

CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql;
-- trailing comment;
`
	got := pg.split(script)
	want := []string{
		"-- the notes\nCREATE TABLE notes (id TEXT PRIMARY KEY, title TEXT DEFAULT 'a;b')",
		"/* index; */ CREATE INDEX notes_title ON notes (title)",
		"CREATE FUNCTION f() RETURNS int AS $$ SELECT 1; $$ LANGUAGE sql",
	}
	if !slices.Equal(got, want) {
		t.Errorf("split =\n%q\nwant\n%q", got, want)
	}
	if got := my.split("INSERT INTO t VALUES ('a\\';b'); # c;\nSELECT `x;y`"); len(got) != 2 || got[1] != "# c;\nSELECT `x;y`" {
		t.Errorf("mysql split = %q", got)
	}
	if got := pg.split("  ;; -- nothing\n"); len(got) != 0 {
		t.Errorf("empty = %q", got)
	}
}

func FuzzRebind(f *testing.F) {
	for _, s := range []string{"SELECT ?", "'?'", "$a$?$a$", "??", "-- ?\n?", "/* ? */?", "$1?"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, q string) {
		out := pg.rebind(q)
		// Without placeholders, nothing changes.
		if !strings.Contains(q, "?") && out != q {
			t.Fatalf("rebind changed %q to %q", q, out)
		}
		// Statements survive splitting: no code is lost.
		for _, l := range []lexer{pg, my} {
			for _, s := range l.split(q) {
				if !strings.Contains(q, s) {
					t.Fatalf("split produced %q, not in %q", s, q)
				}
			}
		}
	})
}
