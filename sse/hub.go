package sse

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/smxgit/tenon/web"
)

// Config is the sse section.
type Config struct {
	// KeepAlive is the interval of the comment that keeps proxies and
	// load balancers from closing an idle stream.
	KeepAlive time.Duration `cfg:"keep-alive" default:"15s"`
	// MaxStreams is the most streams open at once on this instance; above,
	// a new stream is refused with a 503.
	MaxStreams int `cfg:"max-streams" default:"10000"`
	// MaxAge closes a stream after this time (give or take 10%): the
	// client reconnects at once and goes through the route's access rule
	// again, so a logout or a revoked right stops the events.
	MaxAge time.Duration `cfg:"max-age" default:"5m"`
}

func (c Config) check() error {
	switch {
	case c.KeepAlive <= 0:
		return fmt.Errorf("sse.keep-alive: %v must be positive", c.KeepAlive)
	case c.MaxStreams <= 0:
		return fmt.Errorf("sse.max-streams: %d must be positive", c.MaxStreams)
	case c.MaxAge <= 0:
		return fmt.Errorf("sse.max-age: %v must be positive", c.MaxAge)
	}
	return nil
}

// bufferSize is the events a stream holds for a client that reads slowly;
// one more closes the stream.
const bufferSize = 32

// Hub keeps the open streams of this instance by topic and delivers what
// is published to them. The module provides it: a.Need[*sse.Hub]().
type Hub struct {
	cfg       Config
	log       *slog.Logger
	writeWait time.Duration // the longest one write to a client may take

	mu     sync.Mutex
	topics map[string]map[*stream]struct{}
	n      int
	closed bool
	shut   chan struct{}

	transport Transport // nil: this instance only
	linked    bool      // sse.Module was installed
}

func newHub(c Config, log *slog.Logger) *Hub {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Hub{cfg: c, log: log, writeWait: 10 * time.Second, topics: map[string]map[*stream]struct{}{}, shut: make(chan struct{})}
}

// Subscribe returns the stream of topics for the client of the request:
// a view that the router serves as is. Call it from a page route's
// handler once that handler has checked who asks; the browser never names
// the topics. It answers 503 when the instance has sse.max-streams open,
// or is shutting down.
func (h *Hub) Subscribe(ctx context.Context, topics ...string) (web.View, error) {
	if len(topics) == 0 {
		return nil, errors.New("sse: Subscribe needs a topic")
	}
	for _, t := range topics {
		if !validTopic(t) {
			return nil, fmt.Errorf("sse: invalid topic %q: want [a-z0-9:_.-], at most 128 bytes (see sse.Topic)", t)
		}
	}
	h.mu.Lock()
	closed, full := h.closed, h.n >= h.cfg.MaxStreams
	h.mu.Unlock()
	if closed {
		return nil, unavailable("the server is shutting down")
	}
	if full {
		return nil, unavailable("too many open streams")
	}
	return &stream{h: h, topics: topics, ch: make(chan Event, bufferSize), done: make(chan struct{})}, nil
}

func unavailable(msg string) *web.Error {
	return web.NewError(http.StatusServiceUnavailable, "unavailable", msg).WithHeader("Retry-After", "5")
}

// Publish sends e to every stream subscribed to topic, on this instance.
// It never waits for a client: a client too slow to take its events has
// its stream closed, and reconnects; a named event already waiting for a
// client with the same data is not queued twice. A page that must not
// miss a change reloads it on reconnection too:
// hx-trigger="orders-changed from:body, htmx:sse:after:connection from:body". An HTML event is rendered here, once,
// with ctx. Publish fails for an invalid topic or event, and, once a relay
// is plugged in, when the relay cannot record the event.
//
// Without a relay, an event reaches this instance's streams only; inside a
// transaction, publish after the commit, so that a rollback sends nothing:
// db.AfterCommit(ctx, func() { hub.Publish(ctx, topic, e) }). With
// sse.Relay(db), it reaches every instance, and an event published inside
// a transaction is sent once that transaction commits.
func (h *Hub) Publish(ctx context.Context, topic string, e Event) error {
	if !validTopic(topic) {
		return fmt.Errorf("sse: invalid topic %q", topic)
	}
	if e.view != nil {
		var b bytes.Buffer
		if err := e.view.Render(ctx, &b); err != nil {
			return fmt.Errorf("sse: render: %w", err)
		}
		// The HTML parser treats \r\n and \r as \n, and NUL bytes and
		// invalid UTF-8 as U+FFFD: the same page, without what an
		// event's data cannot hold, or a database column store.
		s := strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "\uFFFD").Replace(b.String())
		e.Data, e.view = strings.ToValidUTF8(s, "\uFFFD"), nil
	}
	if err := e.check(); err != nil {
		return err
	}
	h.mu.Lock()
	t := h.transport
	h.mu.Unlock()
	if t == nil {
		h.deliver(topic, e)
		return nil
	}
	if err := t.Publish(ctx, topic, e, func() { h.deliver(topic, e) }); err != nil {
		return fmt.Errorf("sse: relay: %w", err)
	}
	return nil
}

// deliver sends e, checked, to the streams of topic on this instance.
func (h *Hub) deliver(topic string, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.topics[topic] {
		if !s.queue(e) {
			continue
		}
		select {
		case s.ch <- e:
		default:
			s.stop()
		}
	}
}

// add registers s, unless the hub is full or closed.
func (h *Hub) add(s *stream) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || h.n >= h.cfg.MaxStreams {
		return false
	}
	h.n++
	for _, t := range s.topics {
		if h.topics[t] == nil {
			h.topics[t] = map[*stream]struct{}{}
		}
		h.topics[t][s] = struct{}{}
	}
	return true
}

func (h *Hub) remove(s *stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.n--
	for _, t := range s.topics {
		delete(h.topics[t], s)
		if len(h.topics[t]) == 0 {
			delete(h.topics, t)
		}
	}
}

// close ends every stream and refuses new ones, when shutdown begins.
func (h *Hub) close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.closed = true
		close(h.shut)
	}
}

// streams is the number of open streams.
func (h *Hub) streams() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n
}
