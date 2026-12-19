// #region head
package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

// #endregion head

// #region controller
// AuthPages signs people up, in and out. Its routes say "public": anyone
// may open them, logged in or not.
//
//tenon:controller
type AuthPages struct {
	users *Users
	auth  *security.Auth
}

// NewAuthPages returns the controller. security.Auth checks passwords and
// slows down repeated failures, per account and per address.
func NewAuthPages(users *Users) *AuthPages {
	return &AuthPages{users: users, auth: security.NewAuth(security.AuthOptions{Accounts: users})}
}

// AccountInput is the sign-up and the login form.
type AccountInput struct {
	Email    string `form:"email" validate:"trim"`
	Password string `form:"password"`
}

// #endregion controller

// #region signup
// SignupPage shows the sign-up form.
//
//tenon:get /signup public
func (p *AuthPages) SignupPage(_ context.Context, _ web.NoInput) (web.View, error) {
	return signupPage(AccountInput{}, nil), nil
}

// Signup creates the account and logs it in.
//
//tenon:post /signup public
func (p *AuthPages) Signup(ctx context.Context, in AccountInput) (web.View, error) {
	problems := map[string]string{}
	if !strings.Contains(in.Email, "@") || len(in.Email) > 254 {
		problems["email"] = "must be an email address"
	}
	if n := utf8.RuneCountInString(in.Password); n < 12 || n > 256 {
		problems["password"] = "must have at least 12 characters"
	}
	if len(problems) > 0 {
		return web.WithStatus(signupPage(in, problems), http.StatusUnprocessableEntity), nil
	}
	hash, err := security.PBKDF2{}.Hash(in.Password)
	if err != nil {
		return nil, err
	}
	u, err := p.users.Create(ctx, in.Email, hash)
	if e, ok := errors.AsType[*web.Error](err); ok && e.Fields != nil {
		return web.WithStatus(signupPage(in, e.Fields), http.StatusUnprocessableEntity), nil
	}
	if err != nil {
		return nil, err
	}
	if err := logIn(ctx, security.User{ID: idString(u.ID)}, u.Email); err != nil {
		return nil, err
	}
	return web.Redirect("/"), nil
}

// #endregion signup

// #region login
// LoginPage shows the login form.
//
//tenon:get /login public
func (p *AuthPages) LoginPage(_ context.Context, _ web.NoInput) (web.View, error) {
	return loginPage(AccountInput{}, ""), nil
}

// Login checks the password and logs the account in, or shows the form
// again with the reason.
//
//tenon:post /login public
func (p *AuthPages) Login(ctx context.Context, in AccountInput) (web.View, error) {
	u, err := p.auth.Check(ctx, in.Email, in.Password)
	if e, ok := errors.AsType[*web.Error](err); ok && e.Status < 500 {
		return web.WithStatus(loginPage(in, e.Message), e.Status), nil
	}
	if err != nil {
		return nil, err
	}
	if err := logIn(ctx, u, normEmail(in.Email)); err != nil {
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

// #endregion login

// #region session
// keyEmail is where the session keeps the email of the logged-in account.
const keyEmail = "email"

// logIn logs u in and remembers its email in the session.
func logIn(ctx context.Context, u security.User, email string) error {
	if err := security.SetUser(ctx, u); err != nil {
		return err
	}
	return security.SetValue(security.SessionOf(ctx), keyEmail, email)
}

// currentEmail returns the email of the logged-in account, "" when there
// is none.
func currentEmail(ctx context.Context) string {
	s := security.SessionOf(ctx)
	if s == nil {
		return ""
	}
	email, _ := security.GetValue[string](s, keyEmail)
	return email
}

// #endregion session
