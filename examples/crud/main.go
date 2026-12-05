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
	"net/http"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

//go:embed config
var files embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(files))
}

// wire is the whole application: every dependency is a function call.
func wire(a *tenon.App) error {
	// Reject cross-origin form posts (CSRF) using Sec-Fetch-Site and Origin.
	a.Use(http.NewCrossOriginProtection().Handler)
	a.Access(web.Public())
	a.Layout(web.TemplateLayout(templates, "layout"))

	store := NewStore()
	a.Add("store", store)

	api := &NoteAPI{store: store}
	a.GET("/api/notes", api.List)
	a.GET("/api/notes/{id}", api.Get)
	a.POST("/api/notes", api.Create)
	a.PUT("/api/notes/{id}", api.Update)
	a.DELETE("/api/notes/{id}", api.Delete)

	pages := &NotePages{store: store}
	a.GET("/", pages.List)
	a.POST("/notes", pages.Create)
	a.POST("/notes/{id}/delete", pages.Delete)
	return nil
}
