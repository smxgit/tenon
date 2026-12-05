package main

import (
	"context"
	"embed"
	"errors"
	"html/template"

	"github.com/smxgit/tenon/web"
)

//go:embed templates/*.html
var templateFS embed.FS

var templates = template.Must(template.ParseFS(templateFS, "templates/*.html"))

// NotePages is the HTML controller. Forms work without JavaScript: every
// change answers with a redirect (303, or HX-Redirect under htmx).
//
//tenon:controller
type NotePages struct{ store *Store }

// listData feeds the list template.
type listData struct {
	Notes  []Note
	Title  string
	Body   string
	Errors map[string]string
}

// FormInput is a submitted note form.
type FormInput struct {
	Title string `form:"title"`
	Body  string `form:"body"`
}

// List shows the notes and the creation form.
//
//tenon:get /
func (p *NotePages) List(context.Context, web.NoInput) (web.View, error) {
	return web.Template(templates, "list", listData{Notes: p.store.List()}), nil
}

// Create adds a note, or shows the form again with its errors.
//
//tenon:post /notes
func (p *NotePages) Create(_ context.Context, in FormInput) (web.View, error) {
	_, err := p.store.Create(in.Title, in.Body)
	if e, ok := errors.AsType[*web.Error](err); ok && e.Fields != nil {
		return web.Template(templates, "list", listData{Notes: p.store.List(), Title: in.Title, Body: in.Body, Errors: e.Fields}), nil
	}
	if err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}

// Delete removes a note.
//
//tenon:post /notes/{id}/delete
func (p *NotePages) Delete(_ context.Context, in NoteID) (web.View, error) {
	if err := p.store.Delete(in.ID); err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}
