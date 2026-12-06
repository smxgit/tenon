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

// Note is the resource managed by the example.
type Note struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Store keeps notes in the database.
type Store struct {
	db *data.DB
}

// NewStore returns a store on db.
func NewStore(db *data.DB) *Store { return &Store{db: db} }

const noteColumns = "id, title, body, created_at"

func scanNote(r data.Row, n *Note) error {
	return r.Scan(&n.ID, &n.Title, &n.Body, &n.CreatedAt)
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
	return data.All(ctx, s.db, scanNote, "SELECT "+noteColumns+" FROM notes ORDER BY created_at DESC, id DESC")
}

// Get returns a note or a 404 error.
func (s *Store) Get(ctx context.Context, id uuid.UUID) (Note, error) {
	n, err := data.One(ctx, s.db, scanNote, "SELECT "+noteColumns+" FROM notes WHERE id = ?", id)
	if errors.Is(err, data.ErrNotFound) {
		return Note{}, web.NotFound("no note with this id")
	}
	return n, err
}

// Create validates and stores a new note.
func (s *Store) Create(ctx context.Context, title, body string) (Note, error) {
	if err := validate(title, body); err != nil {
		return Note{}, err
	}
	// Microseconds: the precision every database keeps.
	n := Note{ID: uuid.NewV7(), Title: strings.TrimSpace(title), Body: body, CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	_, err := s.db.Exec(ctx, "INSERT INTO notes ("+noteColumns+") VALUES (?, ?, ?, ?)", n.ID, n.Title, n.Body, n.CreatedAt)
	return n, err
}

// Update replaces the title and body of a note.
func (s *Store) Update(ctx context.Context, id uuid.UUID, title, body string) (Note, error) {
	if err := validate(title, body); err != nil {
		return Note{}, err
	}
	var n Note
	err := s.db.Tx(ctx, func(ctx context.Context) error {
		var err error
		if n, err = s.Get(ctx, id); err != nil {
			return err
		}
		n.Title, n.Body = strings.TrimSpace(title), body
		_, err = s.db.Exec(ctx, "UPDATE notes SET title = ?, body = ? WHERE id = ?", n.Title, n.Body, id)
		return err
	})
	return n, err
}

// Delete removes a note.
func (s *Store) Delete(ctx context.Context, id uuid.UUID) error {
	res, err := s.db.Exec(ctx, "DELETE FROM notes WHERE id = ?", id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return web.NotFound("no note with this id")
	}
	return nil
}
