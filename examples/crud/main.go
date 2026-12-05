// Command crud is a small notes application: a JSON API under /api/notes
// and HTML pages under /, with health probes on the management port.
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
	"io/fs"
	"net/http"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/web"
)

//go:embed config/*.yaml
var configFiles embed.FS

func main() {
	tenon.Run(wire, tenon.WithConfig(config.Options{FS: configFS()}))
}

func configFS() fs.FS {
	sub, err := fs.Sub(configFiles, "config")
	if err != nil {
		panic(err)
	}
	return sub
}

// wire is the whole application: every dependency is a function call.
func wire(a *tenon.App) error {
	// Reject cross-origin form posts (CSRF) using Sec-Fetch-Site and Origin.
	a.Use(http.NewCrossOriginProtection().Handler)

	store := NewStore()
	a.Add("store", store)

	api := &NoteAPI{store: store}
	api.Routes(a.Group("/api/notes", web.Public()))

	pages := &NotePages{store: store}
	pages.Routes(a.Group("/", web.Public(), web.Layout(layout)))
	return nil
}
