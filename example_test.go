package tenon_test

import (
	"context"
	"net/http"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

type Greeter struct{ greeting string }

type GreetIn struct{ Name string }

func (in *GreetIn) Bind(r *http.Request) error {
	in.Name = web.QueryString(r, "name", "world")
	return nil
}

func (g *Greeter) Greet(_ context.Context, in GreetIn) (string, error) {
	return g.greeting + ", " + in.Name, nil
}

// The whole application is wired in main: no reflection, no annotations.
func ExampleRun() {
	tenon.Run(func(a *tenon.App) error {
		g := &Greeter{greeting: "hello"}
		a.Add("greeter", g)

		api := a.Group("/api", web.Public())
		api.GET("/greet", g.Greet) // In and Out inferred from Greet
		return nil
	})
}
