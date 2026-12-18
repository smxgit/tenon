package sse

import (
	"context"
	"fmt"
)

// A Transport carries events between the instances of an application:
// sse.Relay(db) is one, through the application's database. The hub
// publishes through it once one is set with [Hub.SetTransport].
type Transport interface {
	// Publish records e for the other instances, in the transaction of
	// ctx if it has one. It calls deliver, which sends e to this
	// instance's streams, once e is committed, and never if it is not.
	Publish(ctx context.Context, topic string, e Event, deliver func()) error
}

// SetTransport has the hub publish through t, and returns the function
// that delivers to this instance's streams the events t receives from the
// other instances. That function drops, with a log line, an event whose
// topic or content is invalid. Call SetTransport once, while wiring.
func (h *Hub) SetTransport(t Transport) (receive func(topic string, e Event)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.transport != nil {
		panic("sse: SetTransport called twice")
	}
	h.transport = t
	return func(topic string, e Event) {
		err := e.check()
		if !validTopic(topic) {
			err = fmt.Errorf("sse: invalid topic %q", topic)
		}
		if err != nil {
			h.log.Warn("sse: event from another instance dropped", "error", err)
			return
		}
		h.deliver(topic, e)
	}
}
