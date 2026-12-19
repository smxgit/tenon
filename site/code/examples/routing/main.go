// Command routing is the example of the guide page "Routing and
// handlers": typed handlers, their inputs, a controller, a group and
// access rules.
package main

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public()) // routes that say nothing are public

	notes := newNotes()
	a.GET("/notes", notes.List)
	a.GET("/notes/{id}", notes.Get)
	a.POST("/notes", notes.Create)

	api := a.Group("/api/v1")      // a prefix shared by its routes
	api.GET("/notes", notes.List) // GET /api/v1/notes

	a.Mount(&Admin{notes: notes}, web.Require(AdminKey{}))
	return nil
}

// #endregion wire

// #region note
// Note is a short note.
type Note struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
}

// #endregion note

// #region inputs
// NoteID is the input of a route with {id} in its path.
type NoteID struct {
	ID int64 `path:"id"`
}

// Search is read from the query string: /notes?q=tea&page=2.
type Search struct {
	Q    string `query:"q"`
	Page int    `query:"page" default:"1" validate:"min=1"`
}

// NewNote is read from a submitted form.
type NewNote struct {
	Text string `form:"text" validate:"trim,required,max=200"`
}

// #endregion inputs

// #region handlers
// Get answers GET /notes/{id}.
func (n *Notes) Get(ctx context.Context, in NoteID) (Note, error) {
	note, ok := n.find(in.ID)
	if !ok {
		return Note{}, web.NotFound("no such note")
	}
	return note, nil
}

// List answers GET /notes, ten notes a page.
func (n *Notes) List(ctx context.Context, in Search) ([]Note, error) {
	return n.search(in.Q, (in.Page-1)*10, 10), nil
}

// Create answers POST /notes, then sends the browser to the new note.
func (n *Notes) Create(ctx context.Context, in NewNote) (web.View, error) {
	note := n.add(in.Text)
	return web.Redirect("/notes/" + strconv.FormatInt(note.ID, 10)), nil
}

// #endregion handlers

// #region controller
// Admin is a controller: its routes are declared next to its methods.
//
//tenon:controller /admin
type Admin struct {
	notes *Notes
}

// Stats is what /admin/stats answers.
type Stats struct {
	Notes int `json:"notes"`
}

// Stats answers GET /admin/stats.
//
//tenon:get /stats
func (c *Admin) Stats(ctx context.Context, _ web.NoInput) (Stats, error) {
	return Stats{Notes: c.notes.count()}, nil
}

// Delete answers POST /admin/notes/{id}/delete.
//
//tenon:post /notes/{id}/delete
func (c *Admin) Delete(ctx context.Context, in NoteID) (web.NoContent, error) {
	c.notes.remove(in.ID)
	return web.NoContent{}, nil
}

// #endregion controller

// #region rule
// AdminKey lets a request through when it carries the admin's key. A
// real application checks a logged-in user's role instead:
// security.Role("admin").
type AdminKey struct{}

// Authorize runs before the handler.
func (AdminKey) Authorize(r *http.Request) error {
	if r.Header.Get("X-Admin-Key") != "let-me-in" {
		return web.Forbidden("admins only")
	}
	return nil
}

// String names the rule in tenon routes.
func (AdminKey) String() string { return "admin key" }

// #endregion rule

// Notes keeps the notes in memory.
type Notes struct {
	mu    sync.Mutex
	next  int64
	notes []Note
}

func newNotes() *Notes {
	n := &Notes{}
	n.add("Buy tea")
	n.add("Call Ada")
	return n
}

func (n *Notes) add(text string) Note {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.next++
	note := Note{ID: n.next, Text: text}
	n.notes = append(n.notes, note)
	return note
}

func (n *Notes) find(id int64) (Note, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	i := slices.IndexFunc(n.notes, func(x Note) bool { return x.ID == id })
	if i < 0 {
		return Note{}, false
	}
	return n.notes[i], true
}

func (n *Notes) search(q string, from, max int) []Note {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := []Note{}
	for _, x := range n.notes {
		if strings.Contains(strings.ToLower(x.Text), strings.ToLower(q)) {
			out = append(out, x)
		}
	}
	if from >= len(out) {
		return []Note{}
	}
	return out[from:min(from+max, len(out))]
}

func (n *Notes) count() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.notes)
}

func (n *Notes) remove(id int64) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notes = slices.DeleteFunc(n.notes, func(x Note) bool { return x.ID == id })
}
