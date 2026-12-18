// Package jobschema holds the SQL of the jobs tables: tenon add jobs
// copies it into an application's migrations, and the database suite of
// package jobs runs it.
package jobschema

import (
	"embed"
	"strings"
)

//go:embed *.sql
var files embed.FS

func read(name string) string {
	b, err := files.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// Up returns the migration that creates the tables, for the dialect
// named "pg", "mysql" or "sqlite".
func Up(dialect string) string { return read(dialect + ".up.sql") }

// Down returns the migration that drops the tables.
func Down() string { return read("down.sql") }

// Files returns the migration files by suffix: pg.up.sql, mysql.up.sql,
// sqlite.up.sql and down.sql.
func Files() map[string][]byte {
	out := map[string][]byte{}
	for _, n := range []string{"pg.up.sql", "mysql.up.sql", "sqlite.up.sql", "down.sql"} {
		out[n] = []byte(read(n))
	}
	return out
}

// Statements splits the up or down migration of dialect into statements,
// without comments, for a driver that runs one at a time.
func Statements(dialect string, up bool) []string {
	text := Down()
	if up {
		text = Up(dialect)
	}
	var out []string
	for st := range strings.SplitSeq(text, ";") {
		var lines []string
		for l := range strings.SplitSeq(st, "\n") {
			if !strings.HasPrefix(strings.TrimSpace(l), "--") {
				lines = append(lines, l)
			}
		}
		if s := strings.TrimSpace(strings.Join(lines, "\n")); s != "" {
			out = append(out, s)
		}
	}
	return out
}
