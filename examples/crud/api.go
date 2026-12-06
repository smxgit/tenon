package main

import (
	"context"
	"uuid"

	"github.com/smxgit/tenon/web"
)

// NoteAPI is the JSON controller.
//
//tenon:controller /api/notes
type NoteAPI struct{ store *Store }

// NoteID is the input of routes that address one note.
type NoteID struct {
	ID uuid.UUID `path:"id"`
}

// NoteInput is the JSON body of create and update requests, with the id
// when the route has one.
type NoteInput struct {
	ID    uuid.UUID `path:"id"`
	Title string    `json:"title"`
	Body  string    `json:"body"`
}

// List returns every note.
//
//tenon:get /
func (c *NoteAPI) List(ctx context.Context, _ web.NoInput) ([]Note, error) { return c.store.List(ctx) }

// Get returns one note.
//
//tenon:get /{id}
func (c *NoteAPI) Get(ctx context.Context, in NoteID) (Note, error) { return c.store.Get(ctx, in.ID) }

// Create adds a note and answers 201.
//
//tenon:post /
func (c *NoteAPI) Create(ctx context.Context, in NoteInput) (web.Created[Note], error) {
	n, err := c.store.Create(ctx, in.Title, in.Body)
	return web.Created[Note]{Value: n}, err
}

// Update replaces a note.
//
//tenon:put /{id}
func (c *NoteAPI) Update(ctx context.Context, in NoteInput) (Note, error) {
	return c.store.Update(ctx, in.ID, in.Title, in.Body)
}

// Delete removes a note and answers 204.
//
//tenon:delete /{id}
func (c *NoteAPI) Delete(ctx context.Context, in NoteID) (web.NoContent, error) {
	return web.NoContent{}, c.store.Delete(ctx, in.ID)
}
