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
	"github.com/smxgit/tenon/files"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/sse"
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
	// #region access
	// Every route needs a logged-in account unless it says "public".
	a.Access(security.LoggedIn())
	a.Layout(layout)
	a.Install(files.Module())
	a.Install(sse.Module())
	// #endregion access

	db := a.Database(sqlite.Driver())
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	a.Migrations(sub)

	// #region routes
	// Sessions in the database: a restart keeps people logged in.
	a.SessionStore(security.NewSQLStore(db))

	// The pages show errors with errorPage, which offers to log in.
	errorPages := web.ErrorView(func(e *web.Error) web.View { return errorPage(e) })
	books := NewBookRepo(db)
	a.Mount(&BookPages{books: books, files: a.Need[*files.Store](), hub: a.Need[*sse.Hub]()}, errorPages)
	a.Mount(&BookAPI{books: books})
	a.Mount(NewAuthPages(NewUsers(db)), errorPages)
	// #endregion routes
	return nil
}
