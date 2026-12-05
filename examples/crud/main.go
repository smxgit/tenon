// Command crud is a small notes application: a JSON API under /api/notes
// and HTML pages under /, with health probes on the management port.
// Every route needs a logged-in user, except sign-up and login: with a
// password and an optional authenticator app (TOTP), or with a passkey.
//
// Run it locally:
//
//	TENON_PROFILE=dev go run ./examples/crud
//
// Its configuration is embedded (config/*.yaml); environment variables
// and --key=value arguments override it.
package main

import (
	"embed"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

//go:embed config static
var files embed.FS

// passkeyConfig is the "passkeys" configuration section.
type passkeyConfig struct {
	// RPID is the domain passkeys are bound to.
	RPID string `cfg:"rp-id" default:"localhost"`
	// Origins are the exact origins of the site, https://notes.example.
	Origins []string `cfg:"origins"`
}

func main() {
	tenon.Run(wire, tenon.Embed(files))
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
	store := NewStore()
	users := NewUsers()
	a.Add("store", store)
	a.Add("users", users)

	// Each controller declares its routes next to its methods (//tenon:get...).
	a.Mount(&NoteAPI{store: store})
	a.Mount(&NotePages{store: store, users: users})
	a.Mount(NewAuthPages(users))
	a.Mount(&PasskeyAPI{users: users, passkeys: passkeys})
	return nil
}
