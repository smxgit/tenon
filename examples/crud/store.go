package main

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/web"
)

// Note is the resource managed by the example: JSON for the API, a row of
// table notes for its repository.
type Note struct {
	ID        uuid.UUID `json:"id" db:",pk"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at" db:",created"`
}

// NoteRepo is the notes table; tenon generate writes NewNoteRepo, with
// the query of each method from its name.
//
//tenon:repository notes
type NoteRepo interface {
	data.CRUD[Note, uuid.UUID]
	FindAllByOrderByCreatedAtDescIDDesc(ctx context.Context) ([]Note, error)
}

// Store applies the rules of notes over their repository.
type Store struct {
	db    *data.DB
	notes NoteRepo
}

// NewStore returns a store on db.
func NewStore(db *data.DB) *Store { return &Store{db: db, notes: NewNoteRepo(db)} }

// notFound turns the repository's ErrNotFound into a 404.
func notFound(err error) error {
	if errors.Is(err, data.ErrNotFound) {
		return web.NotFound("no note with this id")
	}
	return err
}

// validate returns the invalid fields of a note.
func validate(title, body string) *web.Error {
	fields := map[string]string{}
	switch {
	case strings.TrimSpace(title) == "":
		fields["title"] = "is required"
	case utf8.RuneCountInString(title) > 120:
		fields["title"] = "must be at most 120 characters"
	}
	if utf8.RuneCountInString(body) > 10_000 {
		fields["body"] = "must be at most 10000 characters"
	}
	if len(fields) > 0 {
		return web.Invalid(fields)
	}
	return nil
}

// List returns the notes, newest first.
func (s *Store) List(ctx context.Context) ([]Note, error) {
	return s.notes.FindAllByOrderByCreatedAtDescIDDesc(ctx)
}

// Get returns a note or a 404 error.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (Note, error) {
	n, err := s.notes.FindByID(ctx, id)
	return n, notFound(err)
}

// Create validates and stores a new note; the repository sets its id and
// creation time.
func (s *Store) Create(ctx context.Context, title, body string) (Note, error) {
	if err := validate(title, body); err != nil {
		return Note{}, err
	}
	n := Note{Title: strings.TrimSpace(title), Body: body}
	return n, s.notes.Insert(ctx, &n)
}

// Update replaces the title and body of a note.
func (s *Store) Update(ctx context.Context, id uuid.UUID, title, body string) (Note, error) {
	if err := validate(title, body); err != nil {
		return Note{}, err
	}
	var n Note
	err := s.db.Tx(ctx, func(ctx context.Context) error {
		var err error
		if n, err = s.notes.FindByID(ctx, id); err != nil {
			return err
		}
		n.Title, n.Body = strings.TrimSpace(title), body
		return s.notes.Update(ctx, &n)
	})
	return n, notFound(err)
}

// Delete removes a note.
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	return notFound(s.notes.DeleteByID(ctx, id))
}
