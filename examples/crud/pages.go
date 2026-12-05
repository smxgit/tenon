package main

import (
	"context"
	"embed"
	"errors"
	"html/template"
	"io"
	"net/http"

	"github.com/smxgit/tenon/web"
)

//go:embed templates/*.html
var templateFS embed.FS

var templates = template.Must(template.New("").
	Funcs(template.FuncMap{"htmxPath": web.HTMXPath}).
	ParseFS(templateFS, "templates/*.html"))

// view renders a named template with data.
func view(name string, data any) web.View {
	return web.ViewFunc(func(_ context.Context, w io.Writer) error {
		return templates.ExecuteTemplate(w, name, data)
	})
}

// layout wraps a fragment in the full page.
func layout(content web.View) web.View {
	return web.ViewFunc(func(ctx context.Context, w io.Writer) error {
		if err := templates.ExecuteTemplate(w, "head", nil); err != nil {
			return err
		}
		if err := content.Render(ctx, w); err != nil {
			return err
		}
		return templates.ExecuteTemplate(w, "foot", nil)
	})
}

// NotePages is the HTML controller. Forms work without JavaScript: every
// change answers with a redirect (303, or HX-Redirect under htmx).
type NotePages struct{ store *Store }

// listData feeds the list template.
type listData struct {
	Notes  []Note
	Title  string
	Body   string
	Errors map[string]string
}

// FormInput is a submitted note form.
type FormInput struct{ Title, Body string }

// Bind reads the form fields.
func (in *FormInput) Bind(r *http.Request) error {
	in.Title, in.Body = web.FormString(r, "title"), web.FormString(r, "body")
	return nil
}

// Routes registers the page routes.
func (p *NotePages) Routes(pages *web.PageGroup) {
	pages.GET("/", p.List)
	pages.POST("/notes", p.Create)
	pages.POST("/notes/{id}/delete", p.Delete)
}

// List shows the notes and the creation form.
func (p *NotePages) List(context.Context, web.NoInput) (web.View, error) {
	return view("list", listData{Notes: p.store.List()}), nil
}

// Create adds a note, or shows the form again with its errors.
func (p *NotePages) Create(_ context.Context, in FormInput) (web.View, error) {
	_, err := p.store.Create(in.Title, in.Body)
	if e, ok := errors.AsType[*web.Error](err); ok && e.Fields != nil {
		return view("list", listData{Notes: p.store.List(), Title: in.Title, Body: in.Body, Errors: e.Fields}), nil
	}
	if err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}

// Delete removes a note.
func (p *NotePages) Delete(_ context.Context, in NoteID) (web.View, error) {
	if err := p.store.Delete(in.ID); err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}
