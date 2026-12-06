package web

import (
	"bytes"
	"context"
	"html/template"
	"io"
)

// Template returns a view that renders the template name of t with data.
func Template(t *template.Template, name string, data any) View {
	return ViewFunc(func(_ context.Context, w io.Writer) error {
		return t.ExecuteTemplate(w, name, data)
	})
}

// LayoutData is what a layout template made by [TemplateLayout] receives.
type LayoutData struct {
	Head    template.HTML // htmx, stylesheets and favicon: see [Head]
	Content template.HTML // the page
}

// TemplateLayout makes a layout from the template name of t, which places
// {{.Head}} in its <head> and {{.Content}} in its <body>.
func TemplateLayout(t *template.Template, name string) func(View) View {
	return func(content View) View {
		return ViewFunc(func(ctx context.Context, w io.Writer) error {
			var head, body bytes.Buffer
			if err := Head().Render(ctx, &head); err != nil {
				return err
			}
			if err := content.Render(ctx, &body); err != nil {
				return err
			}
			return t.ExecuteTemplate(w, name, LayoutData{
				//tenon:allow raw-html built by Tenon from escaped values
				Head: template.HTML(head.String()),
				//tenon:allow raw-html rendered by the application's views, which escape their values
				Content: template.HTML(body.String()),
			})
		})
	}
}
