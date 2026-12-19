// Command auth is the example of the guide page "Login".
package main

import (
	"context"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// shop's accounts: ada has a password hashed with weaker settings than
// today's, upgraded at her next login.
func newAccounts() *Accounts {
	weak, _ := security.PBKDF2{Iterations: 1000}.Hash("correct horse battery")
	return &Accounts{byLogin: map[string]*Account{
		"ada@example.com": {ID: "1", Login: "ada@example.com", PasswordHash: weak},
	}}
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(security.LoggedIn()) // every route needs a login, unless it says otherwise
	accounts := newAccounts()
	passkeys, err := security.NewPasskeys(security.PasskeyOptions{
		RPID:    "localhost", // your domain in production, such as "shop.example.com"
		Origins: []string{"http://localhost:8080"},
	})
	if err != nil {
		return err
	}
	a.Mount(&API{
		accounts: accounts,
		auth:     security.NewAuth(security.AuthOptions{Accounts: accounts}),
		codes:    security.NewLimiter(5, time.Second, 15*time.Minute, 15*time.Minute),
		passkeys: passkeys,
	})
	return nil
}

// #endregion wire

// API is the login API of the shop.
//
//tenon:controller /api
type API struct {
	accounts *Accounts
	auth     *security.Auth
	codes    *security.Limiter // failed second-factor codes, per account
	passkeys *security.Passkeys
}

// Credentials is the body of POST /api/login.
type Credentials struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

// Step says what the login needs next: "done", or "totp" for a code.
type Step struct {
	Next string `json:"next"`
}

// pendingKey is where the session keeps an account that gave its password
// and still owes a code.
const pendingKey = "pending-totp"

// #region login
// Login checks the password. Without a second factor, it logs in; with
// one, it remembers the account and asks for a code.
//
//tenon:post /login public
func (p *API) Login(ctx context.Context, in Credentials) (Step, error) {
	u, err := p.auth.Check(ctx, in.Login, in.Password)
	if err != nil {
		return Step{}, err // 401 "invalid login or password", or 429
	}
	if p.secretOf(u.ID) == nil {
		return Step{Next: "done"}, security.SetUser(ctx, u)
	}
	return Step{Next: "totp"}, security.SetValue(security.SessionOf(ctx), pendingKey, u)
}

// #endregion login

// Code is a code from an authenticator app.
type Code struct {
	Code string `json:"code" validate:"required"`
}

// #region totp
// LoginCode finishes a login with the code of the authenticator app.
//
//tenon:post /login/totp public
func (p *API) LoginCode(ctx context.Context, in Code) (Step, error) {
	s := security.SessionOf(ctx)
	u, ok := security.GetValue[security.User](s, pendingKey)
	if !ok {
		return Step{}, web.Unauthorized("log in with your password first")
	}
	if wait := p.codes.Wait(u.ID); wait > 0 {
		return Step{}, web.TooManyRequests("too many wrong codes; try again later", wait)
	}
	if !p.checkCode(u.ID, in.Code) {
		p.codes.Fail(u.ID)
		return Step{}, web.Unauthorized("wrong code")
	}
	p.codes.Reset(u.ID)
	s.Delete(pendingKey)
	return Step{Next: "done"}, security.SetUser(ctx, u) // a new session token
}

// checkCode verifies code for the account id, and refuses a code already
// used: Verify returns the step to store.
func (p *API) checkCode(id, code string) bool {
	p.accounts.mu.Lock()
	defer p.accounts.mu.Unlock()
	a := p.accounts.byID(id)
	step, ok := security.TOTP{Secret: a.TOTPSecret}.Verify(code, time.Now(), a.TOTPStep)
	if ok {
		a.TOTPStep = step
	}
	return ok
}

// #endregion totp

// #region enrol
// Enrolment is what the authenticator app needs: the URI goes in a QR
// code.
type Enrolment struct {
	URI string `json:"uri"`
}

// SetUpTOTP gives the logged-in account a new secret. A real application
// asks for the password (or the current code) before replacing one, and
// keeps the new secret aside until the user types a first code, to be
// sure the app has it.
//
//tenon:post /totp
func (p *API) SetUpTOTP(ctx context.Context, _ web.NoInput) (Enrolment, error) {
	u, _ := security.CurrentUser(ctx)
	p.accounts.mu.Lock()
	defer p.accounts.mu.Unlock()
	a := p.accounts.byID(u.ID)
	a.TOTPSecret, a.TOTPStep = security.NewTOTPSecret(), 0
	return Enrolment{URI: security.TOTP{Secret: a.TOTPSecret}.URI("Shop", a.Login)}, nil
}

// #endregion enrol

// secretOf returns the TOTP secret of the account id, or nil.
func (p *API) secretOf(id string) []byte {
	p.accounts.mu.Lock()
	defer p.accounts.mu.Unlock()
	return p.accounts.byID(id).TOTPSecret
}

// Me is the logged-in user.
type Me struct {
	ID string `json:"id"`
}

// #region me
// Me answers who is logged in; LoggedIn, the default rule, answers 401
// to everyone else.
//
//tenon:get /me
func (p *API) Me(ctx context.Context, _ web.NoInput) (Me, error) {
	u, _ := security.CurrentUser(ctx)
	return Me{ID: u.ID}, nil
}

// Logout ends the session.
//
//tenon:post /logout public
func (p *API) Logout(ctx context.Context, _ web.NoInput) (web.NoContent, error) {
	security.Logout(ctx)
	return web.NoContent{}, nil
}

// #endregion me

// #region passkey
// RegisterPasskey starts adding a passkey to the logged-in account. The
// browser passes the options to navigator.credentials.create, and posts
// the result to a handler that calls FinishRegistration.
//
//tenon:post /passkeys/options
func (p *API) RegisterPasskey(ctx context.Context, _ web.NoInput) (security.CreationOptions, error) {
	u, _ := security.CurrentUser(ctx)
	p.accounts.mu.Lock()
	login := p.accounts.byID(u.ID).Login
	p.accounts.mu.Unlock()
	return p.passkeys.BeginRegistration(ctx, security.PasskeyUser{
		ID:   []byte(u.ID), // in a real application: security.NewPasskeyUserID(), stored once
		Name: login,
	}, nil)
}

// #endregion passkey
