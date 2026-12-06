package main

import (
	"context"
	"encoding/base32"
	"errors"
	"strconv"
	"time"

	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

// AuthPages handles sign-up, login with a password and an optional
// authenticator app (TOTP), logout, and the account page.
//
//tenon:controller
type AuthPages struct {
	users *Users
	auth  *security.Auth
	// totpTries limits the second-factor attempts per account.
	totpTries *security.Limiter
}

// NewAuthPages returns the controller.
func NewAuthPages(users *Users) *AuthPages {
	return &AuthPages{
		users:     users,
		auth:      security.NewAuth(security.AuthOptions{Accounts: users}),
		totpTries: security.NewLimiter(5, time.Second, 15*time.Minute, 15*time.Minute),
	}
}

// Session keys of a login waiting for its second factor, and of a TOTP
// enrolment waiting for its first code.
const (
	keyMFAUser   = "mfa.user"
	keyMFASince  = "mfa.since"
	keyTOTPSetup = "totp.setup"
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// formData feeds the login, sign-up and TOTP templates.
type formData struct {
	Email string
	Error string
}

// LoginInput is the login form.
type LoginInput struct {
	Email    string `form:"email" validate:"trim"`
	Password string `form:"password"`
}

// SignupInput is the sign-up form.
type SignupInput struct {
	Email    string `form:"email" validate:"trim,required,email,max=254"`
	Password string `form:"password" validate:"required,min=12,max=256"`
}

// CodeInput is a one-time code.
type CodeInput struct {
	Code string `form:"code" validate:"trim,required,max=10"`
}

// LoginPage shows the login form.
//
//tenon:get /login public
func (p *AuthPages) LoginPage(context.Context, web.NoInput) (web.View, error) {
	return web.Template(templates, "login", formData{}), nil
}

// Login checks the password, then asks for the TOTP code when the
// account has one.
//
//tenon:post /login public
func (p *AuthPages) Login(ctx context.Context, in LoginInput) (web.View, error) {
	u, err := p.auth.Check(ctx, in.Email, in.Password)
	if e, ok := errors.AsType[*web.Error](err); ok && e.Status < 500 {
		return web.Template(templates, "login", formData{Email: in.Email, Error: e.Message}), nil
	}
	if err != nil {
		return nil, err
	}
	usr, err := p.users.Get(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	if usr.TOTPSecret == nil {
		if err := security.SetUser(ctx, u); err != nil {
			return nil, err
		}
		return web.Redirect("/"), nil
	}
	// Half logged in: a new session token, the account remembered, no user.
	s := security.SessionOf(ctx)
	s.Renew()
	s.Set(keyMFAUser, u.ID)
	s.Set(keyMFASince, strconv.FormatInt(time.Now().Unix(), 10))
	return web.Redirect("/login/totp"), nil
}

// pendingMFA returns the account waiting for its second factor.
func (p *AuthPages) pendingMFA(ctx context.Context) (User, bool) {
	s := security.SessionOf(ctx)
	id, ok := s.Get(keyMFAUser)
	since, _ := s.Get(keyMFASince)
	t, err := strconv.ParseInt(since, 10, 64)
	if !ok || err != nil || time.Since(time.Unix(t, 0)) > 5*time.Minute {
		return User{}, false
	}
	usr, err := p.users.Get(ctx, id)
	return usr, err == nil
}

// TOTPPage asks for the code of the authenticator app.
//
//tenon:get /login/totp public
func (p *AuthPages) TOTPPage(ctx context.Context, _ web.NoInput) (web.View, error) {
	if _, ok := p.pendingMFA(ctx); !ok {
		return web.Redirect("/login"), nil
	}
	return web.Template(templates, "totp", formData{}), nil
}

// TOTP checks the code and finishes the login.
//
//tenon:post /login/totp public
func (p *AuthPages) TOTP(ctx context.Context, in CodeInput) (web.View, error) {
	usr, ok := p.pendingMFA(ctx)
	if !ok {
		return web.Redirect("/login"), nil
	}
	key := "totp:" + usr.ID
	if wait := p.totpTries.Wait(key); wait > 0 {
		return web.Template(templates, "totp", formData{Error: "Too many attempts; try again in " + wait.Round(time.Second).String() + "."}), nil
	}
	step, ok := security.TOTP{Secret: usr.TOTPSecret}.Verify(in.Code, time.Now(), usr.TOTPStep)
	if !ok {
		p.totpTries.Fail(key)
		return web.Template(templates, "totp", formData{Error: "Wrong code."}), nil
	}
	// Recorded only if newer: two requests with the same code cannot both
	// pass, whatever the instance that serves them.
	if fresh, err := p.users.UseTOTPStep(ctx, usr.ID, step); err != nil {
		return nil, err
	} else if !fresh {
		p.totpTries.Fail(key)
		return web.Template(templates, "totp", formData{Error: "Wrong code."}), nil
	}
	p.totpTries.Reset(key)
	s := security.SessionOf(ctx)
	s.Delete(keyMFAUser)
	s.Delete(keyMFASince)
	if err := security.SetUser(ctx, security.User{ID: usr.ID}); err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}

// SignupPage shows the sign-up form.
//
//tenon:get /signup public
func (p *AuthPages) SignupPage(context.Context, web.NoInput) (web.View, error) {
	return web.Template(templates, "signup", formData{}), nil
}

// Signup creates an account and logs it in.
//
//tenon:post /signup public
func (p *AuthPages) Signup(ctx context.Context, in SignupInput) (web.View, error) {
	hash, err := security.PBKDF2{}.Hash(in.Password)
	if err != nil {
		return nil, err
	}
	u, err := p.users.Create(ctx, in.Email, hash)
	if e, ok := errors.AsType[*web.Error](err); ok && e.Fields != nil {
		return web.Template(templates, "signup", formData{Email: in.Email, Error: "This email is already registered."}), nil
	}
	if err != nil {
		return nil, err
	}
	if err := security.SetUser(ctx, security.User{ID: u.ID}); err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}

// Logout ends the session.
//
//tenon:post /logout public
func (p *AuthPages) Logout(ctx context.Context, _ web.NoInput) (web.View, error) {
	security.Logout(ctx)
	return web.Redirect("/login"), nil
}

// accountData feeds the account template.
type accountData struct {
	Email    string
	TOTP     bool
	Passkeys int
	// Setup is a TOTP enrolment in progress.
	SetupURI, SetupSecret string
	Error                 string
}

// current returns the logged-in account.
func (p *AuthPages) current(ctx context.Context) (User, error) {
	u, _ := security.CurrentUser(ctx)
	usr, err := p.users.Get(ctx, u.ID)
	if e, ok := errors.AsType[*web.Error](err); ok && e.Status == 404 {
		security.Logout(ctx)
		return User{}, web.Unauthorized("login required")
	}
	return usr, err
}

func (p *AuthPages) account(usr User, data accountData) web.View {
	data.Email, data.TOTP, data.Passkeys = usr.Email, usr.TOTPSecret != nil, len(usr.Passkeys)
	return web.Template(templates, "account", data)
}

// Account shows the account and its second factors.
//
//tenon:get /account
func (p *AuthPages) Account(ctx context.Context, _ web.NoInput) (web.View, error) {
	usr, err := p.current(ctx)
	if err != nil {
		return nil, err
	}
	return p.account(usr, accountData{}), nil
}

// StartTOTP makes a secret to scan in an authenticator app; it is kept in
// the session until a first code confirms it.
//
//tenon:post /account/totp
func (p *AuthPages) StartTOTP(ctx context.Context, _ web.NoInput) (web.View, error) {
	usr, err := p.current(ctx)
	if err != nil {
		return nil, err
	}
	secret := security.NewTOTPSecret()
	security.SessionOf(ctx).Set(keyTOTPSetup, b32.EncodeToString(secret))
	return p.account(usr, accountData{
		SetupURI: security.TOTP{Secret: secret}.URI("Tenon Notes", usr.Email), SetupSecret: b32.EncodeToString(secret),
	}), nil
}

// ConfirmTOTP enables the authenticator app once its code is right.
//
//tenon:post /account/totp/confirm
func (p *AuthPages) ConfirmTOTP(ctx context.Context, in CodeInput) (web.View, error) {
	usr, err := p.current(ctx)
	if err != nil {
		return nil, err
	}
	s := security.SessionOf(ctx)
	enc, _ := s.Get(keyTOTPSetup)
	secret, err := b32.DecodeString(enc)
	if err != nil || len(secret) == 0 {
		return web.Redirect("/account"), nil
	}
	step, ok := security.TOTP{Secret: secret}.Verify(in.Code, time.Now(), 0)
	if !ok {
		return p.account(usr, accountData{
			SetupURI: security.TOTP{Secret: secret}.URI("Tenon Notes", usr.Email), SetupSecret: enc, Error: "Wrong code: try the next one.",
		}), nil
	}
	s.Delete(keyTOTPSetup)
	if err := p.users.SetTOTP(ctx, usr.ID, secret, step); err != nil {
		return nil, err
	}
	return web.Redirect("/account"), nil
}
