package main

import (
	"context"
	"strings"
	"sync"

	"github.com/smxgit/tenon/security"
)

// #region accounts
// Account is a user of the shop. A real application keeps it in the
// database; a map keeps the example short.
type Account struct {
	ID           string
	Login        string
	PasswordHash string
	TOTPSecret   []byte // nil until a second factor is set up
	TOTPStep     int64  // the last code accepted, so it is not used twice
}

// Accounts is what security.Auth asks for an account by its login.
type Accounts struct {
	mu      sync.Mutex
	byLogin map[string]*Account
}

// Account implements security.Accounts.
func (s *Accounts) Account(_ context.Context, login string) (security.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.byLogin[strings.ToLower(strings.TrimSpace(login))]
	if !ok {
		return security.Account{}, security.ErrNoAccount
	}
	return security.Account{ID: a.ID, PasswordHash: a.PasswordHash}, nil
}

// UpdatePasswordHash implements security.PasswordUpdater: Auth calls it
// at login when the stored hash is weaker than today's.
func (s *Accounts) UpdatePasswordHash(_ context.Context, id, hash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.byLogin {
		if a.ID == id {
			a.PasswordHash = hash
		}
	}
	return nil
}

// #endregion accounts

// byID returns the account with id; the caller holds s.mu.
func (s *Accounts) byID(id string) *Account {
	for _, a := range s.byLogin {
		if a.ID == id {
			return a
		}
	}
	return nil
}
