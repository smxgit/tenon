package main

import (
	"context"

	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

// PasskeyAPI is the JSON side of passkeys, called by static/passkeys.js.
//
//tenon:controller
type PasskeyAPI struct {
	users    *Users
	passkeys *security.Passkeys
}

// RegisterInput is a new passkey, as the browser's toJSON() gives it.
type RegisterInput struct {
	Credential security.RegistrationResponse `json:"credential"`
}

// PasskeyLoginInput is a passkey login, as the browser's toJSON() gives it.
type PasskeyLoginInput struct {
	Credential security.LoginResponse `json:"credential"`
}

// RegisterOptions starts adding a passkey to the logged-in account.
//
//tenon:post /account/passkeys/options
func (c *PasskeyAPI) RegisterOptions(ctx context.Context, _ web.NoInput) (security.CreationOptions, error) {
	u, _ := security.CurrentUser(ctx)
	usr, ok := c.users.Get(u.ID)
	if !ok {
		return security.CreationOptions{}, web.Unauthorized("login required")
	}
	return c.passkeys.BeginRegistration(ctx, security.PasskeyUser{ID: usr.Handle, Name: usr.Email}, usr.Passkeys)
}

// Register stores the new passkey.
//
//tenon:post /account/passkeys
func (c *PasskeyAPI) Register(ctx context.Context, in RegisterInput) (web.NoContent, error) {
	u, _ := security.CurrentUser(ctx)
	k, err := c.passkeys.FinishRegistration(ctx, in.Credential)
	if err != nil {
		return web.NoContent{}, err
	}
	return web.NoContent{}, c.users.Update(u.ID, func(usr *User) { usr.Passkeys = append(usr.Passkeys, k) })
}

// LoginOptions starts a login with any passkey of the site.
//
//tenon:post /login/passkey/options public
func (c *PasskeyAPI) LoginOptions(ctx context.Context, _ web.NoInput) (security.RequestOptions, error) {
	return c.passkeys.BeginLogin(ctx, nil)
}

// Login checks the passkey and logs its owner in. A passkey with user
// verification is a full login: no second factor is asked.
//
//tenon:post /login/passkey public
func (c *PasskeyAPI) Login(ctx context.Context, in PasskeyLoginInput) (web.NoContent, error) {
	k, err := c.passkeys.FinishLogin(ctx, in.Credential, c.users.Passkey)
	if err != nil {
		return web.NoContent{}, err
	}
	usr, ok := c.users.SavePasskey(k)
	if !ok {
		return web.NoContent{}, web.Unauthorized("the passkey was not accepted")
	}
	return web.NoContent{}, security.SetUser(ctx, security.User{ID: usr.ID})
}
