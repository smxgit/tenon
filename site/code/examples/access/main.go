// Command access is the example of the guide page "Access rules and rate
// limits".
package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(security.LoggedIn()) // the rule of every route that says nothing

	a.GET("/", home, web.Public()) // anyone
	a.GET("/account", account)     // logged in: the default
	a.GET("/users/{id}/orders", orders, web.Require(OwnerOrAdmin{}))

	admin := a.Group("/admin", security.Role("admin")) // the whole group
	admin.GET("/stats", stats)

	coupons := &Coupons{failures: security.NewLimiter(3, time.Second, time.Minute, 10*time.Minute)}
	a.POST("/api/coupons/check", coupons.Check, web.Public())
	return wireDemo(a)
}

// #endregion wire

// wireDemo adds a login for anyone, for the example's tests only.
func wireDemo(a *tenon.App) error {
	a.POST("/demo-login", demoLogin, web.Public()) // never in an application
	return nil
}

// #region rule
// OwnerOrAdmin lets a user read their own orders, and an admin anyone's.
type OwnerOrAdmin struct{}

// Authorize runs before the handler, with the request.
func (OwnerOrAdmin) Authorize(r *http.Request) error {
	u, ok := security.CurrentUser(r.Context())
	switch {
	case !ok:
		return web.Unauthorized("login required")
	case u.ID == r.PathValue("id") || u.HasRole("admin"):
		return nil
	}
	return web.Forbidden("these are not your orders")
}

// String names the rule in tenon routes.
func (OwnerOrAdmin) String() string { return "owner-or-admin" }

// #endregion rule

// #region limit
// Coupons checks coupon codes. Guessing codes is slowed down per client
// address: after 3 free wrong codes, each new one makes the client wait,
// 1 second, then 2, 4… up to a minute.
type Coupons struct {
	failures *security.Limiter
}

// Coupon is the body of POST /api/coupons/check.
type Coupon struct {
	Code string `json:"code" validate:"required,max=32"`
}

// Discount is what a coupon gives.
type Discount struct {
	Percent int `json:"percent"`
}

// Check answers the discount of a code.
func (c *Coupons) Check(ctx context.Context, in Coupon) (Discount, error) {
	key := security.AddrKey(web.ClientIP(ctx))
	if wait := c.failures.Wait(key); wait > 0 {
		return Discount{}, web.TooManyRequests("too many wrong codes", wait)
	}
	if in.Code != "WELCOME10" {
		c.failures.Fail(key)
		return Discount{}, web.NotFound("no such coupon")
	}
	return Discount{Percent: 10}, nil
}

// #endregion limit

// Text is a plain answer.
type Text struct {
	Message string `json:"message"`
}

func home(ctx context.Context, _ web.NoInput) (Text, error) {
	return Text{"welcome"}, nil
}

func account(ctx context.Context, _ web.NoInput) (Text, error) {
	u, _ := security.CurrentUser(ctx)
	return Text{"account of user " + u.ID}, nil
}

// UserID is the {id} of /users/{id}/orders.
type UserID struct {
	ID string `path:"id"`
}

func orders(ctx context.Context, in UserID) (Text, error) {
	return Text{"orders of user " + in.ID}, nil
}

func stats(ctx context.Context, _ web.NoInput) (Text, error) {
	return Text{"42 orders today"}, nil
}

// DemoUser is the body of POST /demo-login.
type DemoUser struct {
	ID    string `json:"id" validate:"required"`
	Roles string `json:"roles"`
}

// demoLogin logs in as anyone: it stands for a real login (see the page
// "Login") and must never exist in an application.
func demoLogin(ctx context.Context, in DemoUser) (web.NoContent, error) {
	if in.ID == "" {
		return web.NoContent{}, errors.New("no id")
	}
	var roles []string
	if in.Roles != "" {
		roles = strings.Split(in.Roles, ",")
	}
	return web.NoContent{}, security.SetUser(ctx, security.User{ID: in.ID, Roles: roles})
}
