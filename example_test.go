package tenon_test

import (
	"context"
	"log/slog"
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

// Version is the version of the application's module, read from the
// binary: the git tag it was built from, such as v1.2.0.
func ExampleVersion() {
	slog.Info("starting", "version", tenon.Version())
}

// Clock is a module: one line in the wiring function switches it on.
type Clock struct{}

// Install registers the module's route.
func (Clock) Install(a *tenon.App) error {
	a.GET("/time", func(context.Context, web.NoInput) (string, error) { return "now", nil }, web.Public())
	return nil
}

// A module is installed during wiring, before the code that uses it.
func ExampleApp_Install() {
	tenon.Run(func(a *tenon.App) error {
		a.Install(Clock{})
		return nil
	})
}
