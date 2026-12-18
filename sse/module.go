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

// Install provides the hub and links the extension.
func (module) Install(a *tenon.App) error {
	h, err := hubOf(a)
	if err != nil {
		return err
	}
	h.linked = true
	a.Router().HTMXExtension("sse")
	return nil
}

// hubOf returns the hub of a; the first module that asks, sse.Module or
// sse.Relay, in any order, binds the sse section and provides it.
func hubOf(a *tenon.App) (*Hub, error) {
	if h, ok := a.Lookup[*Hub](); ok {
		return h, nil
	}
	c, err := config.BindErr[Config](a.Config(), "sse")
	if err != nil {
		return nil, err
	}
	if err := c.check(); err != nil {
		return nil, err
	}
	h := newHub(c, a.Logger())
	a.Provide(h)
	a.OnShutdown(h.close)
	return h, nil
}
