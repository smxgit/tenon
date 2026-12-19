// Command security is the example of the guide page "Security defaults".
package main

import (
	"context"
	"embed"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

//go:embed config
var assets embed.FS

func main() {
	tenon.Run(wire, tenon.Embed(assets))
}

func wire(a *tenon.App) error {
	a.Access(web.Public())
	a.GET("/", visit)
	a.POST("/notes", saveNote)
	return nil
}

// #region session
// visit counts the visits of this browser in its session.
func visit(ctx context.Context, _ web.NoInput) (web.View, error) {
	s := security.SessionOf(ctx)
	n, _ := security.GetValue[int](s, "visits")
	n++
	if err := security.SetValue(s, "visits", n); err != nil {
		return nil, err
	}
	return home(n), nil
}

// #endregion session

// Note is the form of POST /notes.
type Note struct {
	Text string `form:"text" validate:"required,max=200"`
}

// saveNote accepts a note; the CSRF protection already refused the
// requests other sites send.
func saveNote(ctx context.Context, in Note) (web.View, error) {
	return web.Redirect("/"), nil
}
