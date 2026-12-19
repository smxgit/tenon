// #region head
package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

// #endregion head

// #region user
// User is an account: a row of the table users. The password is never
// stored, only a hash of it.
type User struct {
	ID           int64 `db:",pk"`
	Email        string
	PasswordHash string
	CreatedAt    time.Time `db:",created"`
}

// UserRepo is the table users.
//
//tenon:repository users
type UserRepo interface {
	data.CRUD[User, int64]
	FindByEmail(ctx context.Context, email string) (User, error)
}

// #endregion user

// #region users
// Users keeps the accounts. Its method Account is what security.Auth
// needs to check a password.
type Users struct {
	db   *data.DB
	repo UserRepo
}

// NewUsers returns the accounts of db.
func NewUsers(db *data.DB) *Users { return &Users{db: db, repo: NewUserRepo(db)} }

// normEmail writes an email the same way whatever its case and spaces.
func normEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// Create adds an account; the email must be new.
func (u *Users) Create(ctx context.Context, email, passwordHash string) (User, error) {
	usr := User{Email: normEmail(email), PasswordHash: passwordHash}
	err := u.repo.Insert(ctx, &usr)
	if err != nil && u.db.Dialect().Unique(err) {
		return User{}, web.Invalid(map[string]string{"email": "is already registered"})
	}
	return usr, err
}

// Account finds the account of an email, for security.Auth.
func (u *Users) Account(ctx context.Context, login string) (security.Account, error) {
	usr, err := u.repo.FindByEmail(ctx, normEmail(login))
	if errors.Is(err, data.ErrNotFound) {
		return security.Account{}, security.ErrNoAccount
	}
	if err != nil {
		return security.Account{}, err
	}
	return security.Account{ID: idString(usr.ID), PasswordHash: usr.PasswordHash}, nil
}

// idString writes an account's id as text, as security.User keeps it.
func idString(id int64) string { return strconv.FormatInt(id, 10) }

// #endregion users
