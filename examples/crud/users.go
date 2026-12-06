package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"uuid"

	"github.com/smxgit/tenon/data"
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

// Users keeps accounts in the database. It is the security.Accounts of
// the password login.
type Users struct {
	db *data.DB
}

// NewUsers returns a user store on db.
func NewUsers(db *data.DB) *Users { return &Users{db: db} }

func normEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// b64 encodes binary values for text columns.
var b64 = base64.RawURLEncoding

const userColumns = "id, email, password_hash, totp_secret, totp_step, handle"

func scanUser(r data.Row, u *User) error {
	var secret *string
	var handle string
	if err := r.Scan(&u.ID, &u.Email, &u.PasswordHash, &secret, &u.TOTPStep, &handle); err != nil {
		return err
	}
	var err error
	if secret != nil {
		if u.TOTPSecret, err = b64.DecodeString(*secret); err != nil {
			return err
		}
	}
	u.Handle, err = b64.DecodeString(handle)
	return err
}

// Create adds an account; the email must be new.
func (u *Users) Create(ctx context.Context, email, passwordHash string) (User, error) {
	usr := User{ID: uuid.NewV7().String(), Email: normEmail(email), PasswordHash: passwordHash, Handle: security.NewPasskeyUserID()}
	_, err := u.db.Exec(ctx, "INSERT INTO users (id, email, password_hash, totp_step, handle) VALUES (?, ?, ?, 0, ?)",
		usr.ID, usr.Email, usr.PasswordHash, b64.EncodeToString(usr.Handle))
	if err != nil && u.db.Dialect().Unique(err) {
		return User{}, web.Invalid(map[string]string{"email": "is already registered"})
	}
	return usr, err
}

// Get returns the account with id and its passkeys.
func (u *Users) Get(ctx context.Context, id string) (User, error) {
	usr, err := data.One(ctx, u.db, scanUser, "SELECT "+userColumns+" FROM users WHERE id = ?", id)
	if errors.Is(err, data.ErrNotFound) {
		return User{}, web.NotFound("no such account")
	}
	if err != nil {
		return User{}, err
	}
	usr.Passkeys, err = data.All(ctx, u.db, scanPasskey(nil), "SELECT "+passkeyColumns+" FROM passkeys WHERE user_id = ?", id)
	return usr, err
}

// SetTOTP records the TOTP secret of an account (nil to remove it) and the
// last step it accepted.
func (u *Users) SetTOTP(ctx context.Context, id string, secret []byte, step int64) error {
	var s *string
	if secret != nil {
		e := b64.EncodeToString(secret)
		s = &e
	}
	_, err := u.db.Exec(ctx, "UPDATE users SET totp_secret = ?, totp_step = ? WHERE id = ?", s, step, id)
	return err
}

// UseTOTPStep records the last TOTP step accepted for an account, if it is
// newer than the one recorded: a code is accepted once.
func (u *Users) UseTOTPStep(ctx context.Context, id string, step int64) (bool, error) {
	res, err := u.db.Exec(ctx, "UPDATE users SET totp_step = ? WHERE id = ? AND totp_step < ?", step, id, step)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// Account implements security.Accounts.
func (u *Users) Account(ctx context.Context, login string) (security.Account, error) {
	usr, err := data.One(ctx, u.db, scanUser, "SELECT "+userColumns+" FROM users WHERE email = ?", normEmail(login))
	if errors.Is(err, data.ErrNotFound) {
		return security.Account{}, security.ErrNoAccount
	}
	return security.Account{ID: usr.ID, PasswordHash: usr.PasswordHash}, err
}

// UpdatePasswordHash implements security.PasswordUpdater.
func (u *Users) UpdatePasswordHash(ctx context.Context, id, hash string) error {
	_, err := u.db.Exec(ctx, "UPDATE users SET password_hash = ? WHERE id = ?", hash, id)
	return err
}

const passkeyColumns = "id, public_key, sign_count, transports, backup_eligible, backed_up, user_id"

// scanPasskey returns a scanner of passkey rows that also reads the
// owner's id into owner, when owner is not nil.
func scanPasskey(owner *string) func(data.Row, *security.Passkey) error {
	return func(r data.Row, k *security.Passkey) error {
		var id, key, transports, userID string
		if err := r.Scan(&id, &key, &k.SignCount, &transports, &k.BackupEligible, &k.BackedUp, &userID); err != nil {
			return err
		}
		if owner != nil {
			*owner = userID
		}
		var err error
		if k.ID, err = b64.DecodeString(id); err != nil {
			return err
		}
		if k.PublicKey, err = b64.DecodeString(key); err != nil {
			return err
		}
		if transports != "" {
			k.Transports = strings.Split(transports, ",")
		}
		return nil
	}
}

func idHash(id []byte) string {
	h := sha256.Sum256(id)
	return hex.EncodeToString(h[:])
}

// AddPasskey stores a new passkey of an account.
func (u *Users) AddPasskey(ctx context.Context, userID string, k security.Passkey) error {
	_, err := u.db.Exec(ctx, "INSERT INTO passkeys (id_hash, "+passkeyColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		idHash(k.ID), b64.EncodeToString(k.ID), b64.EncodeToString(k.PublicKey), int64(k.SignCount),
		strings.Join(k.Transports, ","), k.BackupEligible, k.BackedUp, userID)
	return err
}

// Passkey finds a passkey by credential ID, for security.Passkeys.FinishLogin.
func (u *Users) Passkey(ctx context.Context, id []byte) (security.Passkey, error) {
	var owner string
	k, err := data.One(ctx, u.db, scanPasskey(&owner), "SELECT "+passkeyColumns+" FROM passkeys WHERE id_hash = ?", idHash(id))
	if errors.Is(err, data.ErrNotFound) {
		return security.Passkey{}, security.ErrNoPasskey
	}
	if err != nil {
		return security.Passkey{}, err
	}
	var handle string
	if err := u.db.QueryRow(ctx, "SELECT handle FROM users WHERE id = ?", owner).Scan(&handle); err != nil {
		return security.Passkey{}, err
	}
	k.UserHandle, err = b64.DecodeString(handle)
	return k, err
}

// SavePasskey stores a passkey after a login (its counter changed) and
// returns its owner.
func (u *Users) SavePasskey(ctx context.Context, k security.Passkey) (User, error) {
	var userID string
	err := u.db.QueryRow(ctx, "SELECT user_id FROM passkeys WHERE id_hash = ?", idHash(k.ID)).Scan(&userID)
	if err != nil {
		return User{}, err
	}
	usr, err := u.Get(ctx, userID)
	if err != nil {
		return User{}, err
	}
	if b64.EncodeToString(usr.Handle) != b64.EncodeToString(k.UserHandle) {
		return User{}, web.Unauthorized("this passkey belongs to another account")
	}
	_, err = u.db.Exec(ctx, "UPDATE passkeys SET sign_count = ?, backed_up = ? WHERE id_hash = ?", int64(k.SignCount), k.BackedUp, idHash(k.ID))
	return usr, err
}
