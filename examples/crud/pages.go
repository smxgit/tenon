package main

import (
	"context"
	"embed"
	"errors"
	"html/template"

	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

//go:embed templates/*.html
var templateFS embed.FS

var templates = template.Must(template.ParseFS(templateFS, "templates/*.html"))

// NotePages is the HTML controller. Forms work without JavaScript: every
// change answers with a redirect (303, or HX-Redirect under htmx).
//
//tenon:controller
type NotePages struct {
	store *Store
	users *Users
}

// listData feeds the list template.
type listData struct {
	Email  string // of the logged-in user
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
func (p *NotePages) List(ctx context.Context, _ web.NoInput) (web.View, error) {
	return p.list(ctx, &listData{})
}

// list renders the list page with data, completed with the notes.
func (p *NotePages) list(ctx context.Context, d *listData) (web.View, error) {
	notes, err := p.store.List(ctx)
	if err != nil {
		return nil, err
	}
	d.Email, d.Notes = p.email(ctx), notes
	return web.Template(templates, "list", d), nil
}

// email returns the address of the logged-in user.
func (p *NotePages) email(ctx context.Context) string {
	u, _ := security.CurrentUser(ctx)
	usr, _ := p.users.Get(ctx, u.ID)
	return usr.Email
}

// Create adds a note, or shows the form again with its errors.
//
//tenon:post /notes
func (p *NotePages) Create(ctx context.Context, in FormInput) (web.View, error) {
	_, err := p.store.Create(ctx, in.Title, in.Body)
	if e, ok := errors.AsType[*web.Error](err); ok && e.Fields != nil {
		return p.list(ctx, &listData{Title: in.Title, Body: in.Body, Errors: e.Fields})
	}
	if err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}

// Delete removes a note.
//
//tenon:post /notes/{id}/delete
func (p *NotePages) Delete(ctx context.Context, in NoteID) (web.View, error) {
	if err := p.store.Delete(ctx, in.ID); err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}
