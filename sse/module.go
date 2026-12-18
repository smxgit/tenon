package sse

import (
	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
)

// Module returns the sse module. It provides a *Hub:
// a.Need[*sse.Hub](), closes its streams when shutdown begins, and has
// web.Head link htmx's hx-sse extension.
func Module() tenon.Module { return module{} }

type module struct{}

// Install binds the sse section and provides the hub.
func (module) Install(a *tenon.App) error {
	c, err := config.BindErr[Config](a.Config(), "sse")
	if err != nil {
		return err
	}
	if err := c.check(); err != nil {
		return err
	}
	h := newHub(c, a.Logger())
	a.Provide(h)
	a.OnShutdown(h.close)
	a.Router().HTMXExtension("sse")
	return nil
}
