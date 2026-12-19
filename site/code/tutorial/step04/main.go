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

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

//go:embed config static
var assets embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// wire is the whole application: every dependency is a function call.
func wire(a *tenon.App) error {
	// Every route is public unless it says otherwise.
	a.Access(web.Public())
	a.Layout(layout)

	// #region routes
	books := newShelf(sample)
	a.Mount(&BookPages{shelf: books})
	a.Mount(&BookAPI{shelf: books})
	// #endregion routes
	return nil
}
