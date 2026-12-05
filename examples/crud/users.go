package main

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"uuid"

	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

// User is an account of the example.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	// TOTPSecret is set once an authenticator app is enrolled; TOTPStep
	// is the last step accepted, against replays.
	TOTPSecret []byte
	TOTPStep   int64
	// Handle is the passkey user handle, random and stable.
	Handle   []byte
	Passkeys []security.Passkey
}

// Users keeps accounts in memory. It is the security.Accounts of the
// password login.
type Users struct {
	mu      sync.RWMutex
	byID    map[string]*User
	byEmail map[string]*User
}

// NewUsers returns an empty user store.
func NewUsers() *Users { return &Users{byID: map[string]*User{}, byEmail: map[string]*User{}} }

func normEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// Create adds an account; the email must be new.
func (u *Users) Create(email, passwordHash string) (User, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	email = normEmail(email)
	if u.byEmail[email] != nil {
		return User{}, web.Invalid(map[string]string{"email": "is already registered"})
	}
	usr := &User{ID: uuid.NewV7().String(), Email: email, PasswordHash: passwordHash, Handle: security.NewPasskeyUserID()}
	u.byID[usr.ID], u.byEmail[email] = usr, usr
	return *usr, nil
}

// Get returns the account with id.
func (u *Users) Get(id string) (User, bool) {
	u.mu.RLock()
	defer u.mu.RUnlock()
	usr, ok := u.byID[id]
	if !ok {
		return User{}, false
	}
	return *usr, true
}

// Update changes the account with id.
func (u *Users) Update(id string, f func(*User)) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	usr, ok := u.byID[id]
	if !ok {
		return web.NotFound("no such account")
	}
	f(usr)
	return nil
}

// Account implements security.Accounts.
func (u *Users) Account(_ context.Context, login string) (security.Account, error) {
	u.mu.RLock()
	defer u.mu.RUnlock()
	usr, ok := u.byEmail[normEmail(login)]
	if !ok {
		return security.Account{}, security.ErrNoAccount
	}
	return security.Account{ID: usr.ID, PasswordHash: usr.PasswordHash}, nil
}

// UpdatePasswordHash implements security.PasswordUpdater.
func (u *Users) UpdatePasswordHash(_ context.Context, id, hash string) error {
	return u.Update(id, func(usr *User) { usr.PasswordHash = hash })
}

// Passkey finds a passkey by credential ID, for security.Passkeys.FinishLogin.
func (u *Users) Passkey(_ context.Context, id []byte) (security.Passkey, error) {
	u.mu.RLock()
	defer u.mu.RUnlock()
	for _, usr := range u.byID {
		for _, k := range usr.Passkeys {
			if bytes.Equal(k.ID, id) {
				return k, nil
			}
		}
	}
	return security.Passkey{}, security.ErrNoPasskey
}

// SavePasskey stores a passkey after a login (its counter changed) and
// returns its owner.
func (u *Users) SavePasskey(k security.Passkey) (User, bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, usr := range u.byID {
		if !bytes.Equal(usr.Handle, k.UserHandle) {
			continue
		}
		for i := range usr.Passkeys {
			if bytes.Equal(usr.Passkeys[i].ID, k.ID) {
				usr.Passkeys[i] = k
				return *usr, true
			}
		}
	}
	return User{}, false
}

// CheckHealth reports the store as healthy; it takes part in /readyz.
func (u *Users) CheckHealth(context.Context) error { return nil }
