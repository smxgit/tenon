package main

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/smxgit/tenon/web"
)

// Note is the resource managed by the example.
type Note struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Store keeps notes in memory. A real application would use the data
// package and a SQL starter (v0.5).
type Store struct {
	mu    sync.RWMutex
	notes map[uuid.UUID]Note
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{notes: make(map[uuid.UUID]Note)} }

// CheckHealth reports the store as healthy; it takes part in /readyz.
func (s *Store) CheckHealth(context.Context) error { return nil }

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
func (s *Store) List() []Note {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Note, 0, len(s.notes))
	for _, n := range s.notes {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b Note) int { return cmp.Compare(b.ID.String(), a.ID.String()) })
	return out
}

// Get returns a note or a 404 error.
func (s *Store) Get(id uuid.UUID) (Note, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.notes[id]
	if !ok {
		return Note{}, web.NotFound("no note with this id")
	}
	return n, nil
}

// Create validates and stores a new note.
func (s *Store) Create(title, body string) (Note, error) {
	if err := validate(title, body); err != nil {
		return Note{}, err
	}
	n := Note{ID: uuid.NewV7(), Title: strings.TrimSpace(title), Body: body, CreatedAt: time.Now().UTC()}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notes[n.ID] = n
	return n, nil
}

// Update replaces the title and body of a note.
func (s *Store) Update(id uuid.UUID, title, body string) (Note, error) {
	if err := validate(title, body); err != nil {
		return Note{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n, ok := s.notes[id]
	if !ok {
		return Note{}, web.NotFound("no note with this id")
	}
	n.Title, n.Body = strings.TrimSpace(title), body
	s.notes[id] = n
	return n, nil
}

// Delete removes a note.
func (s *Store) Delete(id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.notes[id]; !ok {
		return web.NotFound("no note with this id")
	}
	delete(s.notes, id)
	return nil
}
