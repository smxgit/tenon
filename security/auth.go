package security

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/smxgit/tenon/web"
	"github.com/smxgit/tenon/web/jsonc"
)

// Account is what the application's user store returns for a login name.
type Account struct {
	ID           string
	PasswordHash string // a PHC string made by a Hasher
	Roles        []string
}

// Accounts finds accounts by login name (an email, a user name). It
// returns ErrNoAccount when there is none.
type Accounts interface {
	Account(ctx context.Context, login string) (Account, error)
}

// PasswordUpdater is implemented by an Accounts that can store a new hash,
// so that Login upgrades hashes whose parameters became too weak.
type PasswordUpdater interface {
	UpdatePasswordHash(ctx context.Context, id, hash string) error
}

// ErrNoAccount is returned by Accounts for an unknown login.
var ErrNoAccount = errors.New("security: no such account")

// ErrInvalidCredentials is the one answer to a failed login, whether the
// account exists or not.
var ErrInvalidCredentials = web.Unauthorized("invalid login or password")

// User is the identity kept in the session after login.
type User struct {
	ID    string   `json:"id"`
	Roles []string `json:"roles,omitempty"`
}

// The session holds the user as JSON, read on every request: its codec
// avoids reflection.
func init() {
	web.RegisterJSON(web.JSONCodec[User]{Encode: encodeUser, Decode: decodeUser})
}

func encodeUser(enc *jsontext.Encoder, u *User) error {
	if err := errors.Join(enc.WriteToken(jsontext.BeginObject), enc.WriteToken(jsontext.String("id")),
		enc.WriteToken(jsontext.String(u.ID))); err != nil {
		return err
	}
	if len(u.Roles) > 0 {
		if err := errors.Join(enc.WriteToken(jsontext.String("roles")), enc.WriteToken(jsontext.BeginArray)); err != nil {
			return err
		}
		for _, r := range u.Roles {
			if err := enc.WriteToken(jsontext.String(r)); err != nil {
				return err
			}
		}
		if err := enc.WriteToken(jsontext.EndArray); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}

func decodeUser(dec *jsontext.Decoder, u *User) error {
	*u = User{}
	if ok, err := jsonc.BeginObject(dec, "security.User"); err != nil || !ok {
		return err
	}
	for {
		more, err := jsonc.More(dec)
		if err != nil || !more {
			return err
		}
		name, err := jsonc.Name(dec)
		if err != nil {
			return err
		}
		switch name {
		case "id":
			if u.ID, err = jsonc.ReadString(dec, "string"); err != nil {
				return err
			}
		case "roles":
			if ok, err := jsonc.BeginArray(dec, "[]string"); err != nil || !ok {
				if err != nil {
					return err
				}
				continue
			}
			u.Roles = []string{}
			for {
				more, err := jsonc.More(dec)
				if err != nil {
					return err
				}
				if !more {
					break
				}
				r, err := jsonc.ReadString(dec, "string")
				if err != nil {
					return err
				}
				u.Roles = append(u.Roles, r)
			}
		default:
			if err := dec.SkipValue(); err != nil {
				return err
			}
		}
	}
}

// HasRole reports whether u has one of roles.
func (u User) HasRole(roles ...string) bool {
	return slices.ContainsFunc(u.Roles, func(r string) bool { return slices.Contains(roles, r) })
}

const userKey = "tenon.user"

// AuthOptions configures [NewAuth].
type AuthOptions struct {
	Accounts Accounts
	// Hasher verifies passwords; nil means PBKDF2{}.
	Hasher Hasher
	// PerAccount limits failures per login name; nil means 5 free failures,
	// then 1s doubling up to 15 minutes.
	PerAccount *Limiter
	// PerAddress limits failures per client address; nil means 20 free
	// failures (shared addresses, NAT), then 1s doubling up to 15 minutes.
	PerAddress *Limiter
	Log        *slog.Logger
}

// Auth logs users in and out with passwords.
type Auth struct {
	accounts   Accounts
	hasher     Hasher
	perAccount *Limiter
	perAddress *Limiter
	log        *slog.Logger
	dummy      func() string
}

// NewAuth returns password login: Login checks a login and password
// against the accounts, with rate limits, and hashes with PBKDF2 unless
// o.Hasher says otherwise.
func NewAuth(o AuthOptions) *Auth {
	if o.Accounts == nil {
		panic("security: NewAuth needs Accounts")
	}
	a := &Auth{accounts: o.Accounts, hasher: o.Hasher, perAccount: o.PerAccount, perAddress: o.PerAddress, log: o.Log}
	if a.hasher == nil {
		a.hasher = PBKDF2{}
	}
	if a.perAccount == nil {
		a.perAccount = NewLimiter(5, time.Second, 15*time.Minute, 15*time.Minute)
	}
	if a.perAddress == nil {
		a.perAddress = NewLimiter(20, time.Second, 15*time.Minute, 15*time.Minute)
	}
	if a.log == nil {
		a.log = slog.Default()
	}
	// A hash to verify against when the account does not exist, so that
	// both cases cost the same time.
	a.dummy = sync.OnceValue(func() string {
		var b [24]byte
		rand.Read(b[:])
		h, err := a.hasher.Hash(base64.RawStdEncoding.EncodeToString(b[:]))
		if err != nil {
			panic(fmt.Sprintf("security: hash the dummy password: %v", err))
		}
		return h
	})
	return a
}

// Login checks a login name and password, as Check does, then logs the
// user in with [SetUser].
func (a *Auth) Login(ctx context.Context, login, password string) (User, error) {
	u, err := a.Check(ctx, login, password)
	if err != nil {
		return User{}, err
	}
	return u, SetUser(ctx, u)
}

// Check checks a login name and password without logging in, for a login
// that asks for a second factor next. Failures answer
// ErrInvalidCredentials, the same way and in about the same time whether
// the account exists or not; repeated failures answer a 429 with
// Retry-After.
func (a *Auth) Check(ctx context.Context, login, password string) (User, error) {
	acctKey := "login:" + strings.ToLower(strings.TrimSpace(login))
	addrKey := AddrKey(web.ClientIP(ctx))
	if wait := max(a.perAccount.Wait(acctKey), a.perAddress.Wait(addrKey)); wait > 0 {
		return User{}, web.TooManyRequests("too many failed logins; try again later", wait)
	}
	fail := func() (User, error) {
		a.perAccount.Fail(acctKey)
		a.perAddress.Fail(addrKey)
		return User{}, ErrInvalidCredentials
	}
	acc, err := a.accounts.Account(ctx, login)
	if errors.Is(err, ErrNoAccount) {
		_, _, _ = a.hasher.Verify(password, a.dummy())
		return fail()
	}
	if err != nil {
		return User{}, fmt.Errorf("security: find account: %w", err)
	}
	ok, rehash, err := a.hasher.Verify(password, acc.PasswordHash)
	if err != nil {
		return User{}, fmt.Errorf("security: verify password of account %s: %w", acc.ID, err)
	}
	if !ok {
		return fail()
	}
	a.perAccount.Reset(acctKey)
	u := User{ID: acc.ID, Roles: acc.Roles}
	if up, can := a.accounts.(PasswordUpdater); rehash && can {
		if h, err := a.hasher.Hash(password); err == nil {
			if err := up.UpdatePasswordHash(ctx, acc.ID, h); err != nil {
				a.log.WarnContext(ctx, "password hash upgrade failed", "account", acc.ID, "error", err.Error())
			}
		}
	}
	return u, nil
}

// SetUser logs u in: it renews the session token (against fixation) and
// stores u in the session. Login and passkey logins call it; call it
// yourself after any other proof of identity.
func SetUser(ctx context.Context, u User) error {
	s := SessionOf(ctx)
	s.Renew()
	return SetValue(s, userKey, u)
}

// Logout ends the session.
func Logout(ctx context.Context) { SessionOf(ctx).Destroy() }

// CurrentUser returns the logged-in user of the request behind ctx.
func CurrentUser(ctx context.Context) (User, bool) {
	s, _ := ctx.Value(sessionKey{}).(*Session)
	if s == nil {
		return User{}, false
	}
	return GetValue[User](s, userKey)
}

// LoggedIn restricts routes to logged-in users (401 otherwise):
// a.Group("/account", security.LoggedIn()).
func LoggedIn() web.Option { return web.Require(roleRule{}) }

// Role restricts routes to users with one of roles: 401 when not logged
// in, 403 without the role.
func Role(roles ...string) web.Option {
	if len(roles) == 0 {
		panic("security: Role needs at least one role")
	}
	return web.Require(roleRule{roles: roles})
}

type roleRule struct{ roles []string }

func (r roleRule) Authorize(req *http.Request) error {
	u, ok := CurrentUser(req.Context())
	if !ok {
		return web.Unauthorized("login required")
	}
	if len(r.roles) > 0 && !u.HasRole(r.roles...) {
		return web.Forbidden("this page needs the role " + strings.Join(r.roles, " or "))
	}
	return nil
}

func (r roleRule) String() string {
	if len(r.roles) == 0 {
		return "logged-in"
	}
	return "role=" + strings.Join(r.roles, "|")
}
