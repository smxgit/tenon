// Command htmltemplate is the example of the guide page "Pages with
// html/template".
package main

import (
	"context"
	"embed"
	"html/template"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region parse
// templateFS holds the templates, embedded in the binary.
//
//go:embed templates/*.html
var templateFS embed.FS

// templates holds every template of templates/, parsed once at startup:
// a syntax error stops the program before it serves.
var templates = template.Must(template.ParseFS(templateFS, "templates/*.html"))

// #endregion parse

// Product is a product of the shop.
type Product struct {
	Name  string
	Price string
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())
	a.Layout(web.TemplateLayout(templates, "layout"))
	a.GET("/products", products)
	return nil
}

// products renders the template "products" with the list as its data.
func products(ctx context.Context, _ web.NoInput) (web.View, error) {
	list := []Product{{"Green tea", "4.50 €"}, {"<b>Espresso</b>", "3.20 €"}}
	return web.Template(templates, "products", list), nil
}

// #endregion wire
