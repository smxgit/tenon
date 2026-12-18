package sse

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"sync"
	"time"
)

// stream is the events of some topics for one client.
type stream struct {
	h      *Hub
	topics []string
	ch     chan Event
	done   chan struct{}
	once   sync.Once

	mu     sync.Mutex
	queued map[string]bool // named events waiting in ch, by name and data
}

// queue reports whether e should be sent: a named event already waiting
// with the same data is not sent twice, so a burst of one signal is one
// event, not a full buffer.
func (s *stream) queue(e Event) bool {
	if e.Name == "" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := e.Name + "\x00" + e.Data
	if s.queued[k] {
		return false
	}
	if s.queued == nil {
		s.queued = map[string]bool{}
	}
	s.queued[k] = true
	return true
}

// dequeued marks e as taken from ch.
func (s *stream) dequeued(e Event) {
	if e.Name != "" {
		s.mu.Lock()
		delete(s.queued, e.Name+"\x00"+e.Data)
		s.mu.Unlock()
	}
}

// stop closes the stream: its client fell behind.
func (s *stream) stop() { s.once.Do(func() { close(s.done) }) }

// Render implements web.View; a stream is served, not rendered.
func (s *stream) Render(context.Context, io.Writer) error {
	return errors.New("sse: a stream is served by its ServeHTTP, not rendered")
}

// ServeHTTP writes the stream until the client leaves, the server shuts
// down, the client falls behind, or sse.max-age passes.
func (s *stream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := s.h
	if !h.add(s) {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "too many open streams", http.StatusServiceUnavailable)
		return
	}
	defer h.remove(s)
	rc := http.NewResponseController(w)
	// The stream outlives server.read-timeout and write-timeout; each
	// write gets its own deadline instead, cleared once it is done, so
	// that a client that stops reading cannot hold the goroutine.
	_ = rc.SetReadDeadline(time.Time{})
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	write := func(f func() error) bool {
		if err := rc.SetWriteDeadline(time.Now().Add(h.writeWait)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return false
		}
		if f() != nil || rc.Flush() != nil {
			return false
		}
		// Clear it again: over HTTP/2, a deadline left set resets the
		// stream when it passes, even with no write pending.
		err := rc.SetWriteDeadline(time.Time{})
		return err == nil || errors.Is(err, http.ErrNotSupported)
	}
	if !write(func() error {
		w.WriteHeader(http.StatusOK)
		_, err := io.WriteString(w, ": connected\n\n")
		return err
	}) {
		return
	}
	keep := time.NewTicker(h.cfg.KeepAlive)
	defer keep.Stop()
	age := time.NewTimer(time.Duration(float64(h.cfg.MaxAge) * (0.9 + 0.2*rand.Float64())))
	defer age.Stop()
	for {
		var ok bool
		select {
		case <-r.Context().Done():
			return
		case <-s.done:
			return
		case <-h.shut:
			return
		case <-age.C:
			return
		case e := <-s.ch:
			s.dequeued(e)
			ok = write(func() error { return writeEvent(w, e) })
		case <-keep.C:
			ok = write(func() error { _, err := io.WriteString(w, ": keep-alive\n\n"); return err })
		}
		if !ok {
			return
		}
	}
}
