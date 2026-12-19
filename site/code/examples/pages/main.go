// Command pages is the example of the guide page "Pages, layouts and
// htmx".
package main

import (
	"context"
	"embed"
	"strings"
	"sync/atomic"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

//go:embed static
var assets embed.FS // static/ is served under /static

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())
	a.Layout(layout)

	a.Page("/", home())
	a.Page("/thanks", thanks())
	a.GET("/hello/{name}", hello)
	var clicks atomic.Int64
	a.POST("/count", func(ctx context.Context, _ web.NoInput) (web.View, error) {
		return count(ctx, &clicks), nil
	})
	a.POST("/subscribe", subscribe)
	return nil
}

// #endregion wire

// Name is the {name} of /hello/{name}.
type Name struct {
	Name string `path:"name"`
}

// #region hello
// hello returns a component: Tenon renders it inside the layout.
func hello(ctx context.Context, in Name) (web.View, error) {
	return greeting(in.Name), nil
}

// #endregion hello

// #region count
// count answers the button. htmx gets the new counter alone, and an
// event; a browser without JavaScript goes back to the home page.
func count(ctx context.Context, clicks *atomic.Int64) web.View {
	n := clicks.Add(1)
	if !web.IsHTMX(ctx) {
		return web.Redirect("/")
	}
	web.Trigger(ctx, "counted")
	return counter(int(n))
}

// #endregion count

// Subscription is the form of the home page.
type Subscription struct {
	Email string `form:"email" validate:"trim"`
}

// #region subscribe
// subscribe shows the form again with a 422 when the email is wrong;
// otherwise it sends the browser to the thanks page.
func subscribe(ctx context.Context, in Subscription) (web.View, error) {
	if !strings.Contains(in.Email, "@") {
		return web.WithStatus(subscribeForm(in.Email, "Enter an email address"), 422), nil
	}
	return web.Redirect("/thanks"), nil
}

// #endregion subscribe
