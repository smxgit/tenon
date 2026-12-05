package main

import (
	"context"
	"embed"
	"html/template"

	"github.com/smxgit/tenon/web"
)

//go:embed templates/*.html
var templateFS embed.FS

var templates = template.Must(template.ParseFS(templateFS, "templates/*.html"))

// layout wraps every page in templates/layout.html; htmx requests that
// target part of the page get the fragment alone.
var layout = web.TemplateLayout(templates, "layout")

func home() web.View { return web.Template(templates, "home", nil) }

// greet renders the greeting; with htmx it replaces #greeting only.
func greet(_ context.Context, in NameInput) (web.View, error) {
	return web.Template(templates, "greeting", in.Name), nil
}
