// Command bookshelf is a Tenon application: HTML pages and a JSON API, with
// health probes on the management port.
//
// Develop with live reload:
//
//	go tool tenon dev
//
// config/ and static/ are embedded in the binary; environment variables
// (TENON_...) and --key=value arguments override the configuration.
package main

import (
	"embed"
	"io/fs"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/starters/sqlite"
	"github.com/smxgit/tenon/web"
)

//go:embed config static
var assets embed.FS

// migrations are the SQL migrations, applied in order: see their README.
//
//go:embed migrations
var migrations embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// wire is the whole application: every dependency is a function call.
func wire(a *tenon.App) error {
	// Every route is public unless it says otherwise.
	a.Access(web.Public())
	a.Layout(layout)

	db := a.Database(sqlite.Driver())
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	a.Migrations(sub)

	// #region routes
	books := NewBookRepo(db)
	a.Mount(&BookPages{books: books})
	a.Mount(&BookAPI{books: books})
	// #endregion routes
	return nil
}
