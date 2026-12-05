package main

import (
	"context"
	"net/http"
	"uuid"

	"github.com/smxgit/tenon/web"
)

// NoteAPI is the JSON controller.
type NoteAPI struct{ store *Store }

// NoteID is the input of routes that address one note.
type NoteID struct{ ID uuid.UUID }

// Bind reads the id path parameter.
func (in *NoteID) Bind(r *http.Request) (err error) {
	in.ID, err = web.PathUUID(r, "id")
	return err
}

// NoteInput is the JSON body of create and update requests.
type NoteInput struct {
	ID    uuid.UUID `json:"-"`
	Title string    `json:"title"`
	Body  string    `json:"body"`
}

// Bind reads the body, and the id when the route has one.
func (in *NoteInput) Bind(r *http.Request) error {
	if r.PathValue("id") != "" {
		id, err := web.PathUUID(r, "id")
		if err != nil {
			return err
		}
		in.ID = id
	}
	return web.DecodeJSON(r, in)
}

// Routes registers the API routes.
func (c *NoteAPI) Routes(api *web.APIGroup) {
	api.GET("/", c.List)
	api.GET("/{id}", c.Get)
	api.POST("/", c.Create)
	api.PUT("/{id}", c.Update)
	api.DELETE("/{id}", c.Delete)
}

// List returns every note.
func (c *NoteAPI) List(context.Context, web.NoInput) ([]Note, error) { return c.store.List(), nil }

// Get returns one note.
func (c *NoteAPI) Get(_ context.Context, in NoteID) (Note, error) { return c.store.Get(in.ID) }

// Create adds a note and answers 201.
func (c *NoteAPI) Create(_ context.Context, in NoteInput) (web.Created[Note], error) {
	n, err := c.store.Create(in.Title, in.Body)
	return web.Created[Note]{Value: n}, err
}

// Update replaces a note.
func (c *NoteAPI) Update(_ context.Context, in NoteInput) (Note, error) {
	return c.store.Update(in.ID, in.Title, in.Body)
}

// Delete removes a note and answers 204.
func (c *NoteAPI) Delete(_ context.Context, in NoteID) (web.NoContent, error) {
	return web.NoContent{}, c.store.Delete(in.ID)
}
