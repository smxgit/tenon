package sqlite_test

import (
	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/starters/sqlite"
)

// The database comes from datasource.url; db is what repositories and
// the SQL session store take.
func ExampleDriver() {
	tenon.Run(func(a *tenon.App) error {
		db := a.Database(sqlite.Driver())
		_ = db
		return nil
	})
}
