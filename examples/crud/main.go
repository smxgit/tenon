// Command crud is a small notes application: a JSON API under /api/notes
// and HTML pages under /, with health probes on the management port. Notes,
// accounts and sessions live in PostgreSQL, MySQL or SQLite.
// Every route needs a logged-in user, except sign-up and login: with a
// password and an optional authenticator app (TOTP), or with a passkey.
//
// Run it locally:
//
//	cd examples/crud && TENON_PROFILE=dev go run .
//
// The dev profile uses SQLite (notes.db) and applies the migrations at
// start. Elsewhere, set datasource.url (TENON_DATASOURCE_URL) and run the
// migrations as a deployment step: TENON_MIGRATE=up ./crud.
//
// Its configuration is embedded (config/*.yaml); environment variables
// and --key=value arguments override it.
package main

import (
	"embed"
	"io/fs"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/starters/mysql"
	"github.com/smxgit/tenon/starters/pg"
	"github.com/smxgit/tenon/starters/sqlite"
	"github.com/smxgit/tenon/web"
)

//go:embed config static
var assets embed.FS

//go:embed migrations
var migrations embed.FS

// passkeyConfig is the "passkeys" configuration section.
type passkeyConfig struct {
	// RPID is the domain passkeys are bound to.
	RPID string `cfg:"rp-id" default:"localhost"`
	// Origins are the exact origins of the site, https://notes.example.
	Origins []string `cfg:"origins"`
}

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// wire is the whole application: every dependency is a function call.
func wire(a *tenon.App) error {
	// Deny by default: routes that anyone may call say "public".
	a.Access(security.LoggedIn())
	a.Layout(web.TemplateLayout(templates, "layout"))

	pk := config.Bind[passkeyConfig](a.Config(), "passkeys")
	passkeys, err := security.NewPasskeys(security.PasskeyOptions{RPID: pk.RPID, RPName: "Tenon Notes", Origins: pk.Origins})
	if err != nil {
		return err
	}
	// The database comes from datasource.url; the example runs on any of
	// the three, an application usually imports one starter.
	db := a.Database(pg.Driver(), mysql.Driver(), sqlite.Driver())
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return err
	}
	a.Migrations(sub)
	// Sessions in the database: every instance sees them.
	a.SessionStore(security.NewSQLStore(db))

	store := NewStore(db)
	users := NewUsers(db)

	// Each controller declares its routes next to its methods (//tenon:get...).
	a.Mount(&NoteAPI{store: store})
	a.Mount(&NotePages{store: store, users: users})
	a.Mount(NewAuthPages(users))
	a.Mount(&PasskeyAPI{users: users, passkeys: passkeys})
	return nil
}
