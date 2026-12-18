package sse

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/web"
)

func testConfig() Config {
	return Config{KeepAlive: 15 * time.Second, MaxStreams: 100, MaxAge: 5 * time.Minute}
}

// serve starts a server whose GET /events subscribes to the topic named
// by the query parameter t (a test shortcut: real handlers choose).
func serve(t *testing.T, h *Hub, configure func(*http.Server)) *httptest.Server {
	t.Helper()
	r := web.NewRouter(web.RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.GET("/events", func(ctx context.Context, in topicInput) (web.View, error) {
		return h.Subscribe(ctx, in.T)
	}, web.Public())
	srv := httptest.NewUnstartedServer(r)
	if configure != nil {
		configure(srv.Config)
	}
	srv.Start()
	t.Cleanup(func() { h.close(); srv.Close() })
	return srv
}

type topicInput struct{ T string }

func (in *topicInput) Bind(r *http.Request) error { in.T = r.URL.Query().Get("t"); return nil }

// client is an open stream.
type client struct {
	resp   *http.Response
	frames chan string
}

func connect(t *testing.T, srv *httptest.Server, topic string) *client {
	t.Helper()
	resp, err := http.Get(srv.URL + "/events?t=" + topic)
	if err != nil {
		t.Fatal(err)
	}
	c := &client{resp: resp, frames: make(chan string, 1000)}
	go c.readFrom(resp.Body)
	t.Cleanup(func() { resp.Body.Close() })
	return c
}

// readFrom sends the frames of body to c.frames, then closes it.
func (c *client) readFrom(body io.Reader) {
	defer close(c.frames)
	br := bufio.NewReader(body)
	var f strings.Builder
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return
		}
		if line == "\n" {
			c.frames <- f.String()
			f.Reset()
			continue
		}
		f.WriteString(line)
	}
}

// next returns the next frame other than a keep-alive, or "" after d.
func (c *client) next(d time.Duration) string {
	timeout := time.After(d)
	for {
		select {
		case f, ok := <-c.frames:
			if !ok {
				return "EOF"
			}
			if f == ": keep-alive\n" {
				continue
			}
			return f
		case <-timeout:
			return ""
		}
	}
}

// ended waits up to d for the stream to end.
func (c *client) ended(d time.Duration) bool {
	timeout := time.After(d)
	for {
		select {
		case _, ok := <-c.frames:
			if !ok {
				return true
			}
		case <-timeout:
			return false
		}
	}
}

func waitStreams(t *testing.T, h *Hub, n int) {
	t.Helper()
	for range 200 {
		if h.streams() == n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("streams = %d, want %d", h.streams(), n)
}

func TestStreamHeaders(t *testing.T) {
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	c := connect(t, serve(t, h, nil), "orders")
	hd := c.resp.Header
	if c.resp.StatusCode != 200 || hd.Get("Content-Type") != "text/event-stream" || hd.Get("Cache-Control") != "no-store" ||
		hd.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("response %d %v", c.resp.StatusCode, hd)
	}
	if f := c.next(time.Second); f != ": connected\n" {
		t.Errorf("first frame %q", f)
	}
}

func TestPublish(t *testing.T) {
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	srv := serve(t, h, nil)
	a, b, other := connect(t, srv, "orders"), connect(t, srv, "orders"), connect(t, srv, "other")
	for _, c := range []*client{a, b, other} {
		c.next(time.Second)
	}
	waitStreams(t, h, 3)
	if err := h.Publish(t.Context(), "orders", Signal("x")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*client{a, b} {
		if f := c.next(time.Second); f != "event: x\ndata: 1\n" {
			t.Errorf("frame %q", f)
		}
	}
	if f := other.next(100 * time.Millisecond); f != "" {
		t.Errorf("other topic got %q", f)
	}
	view := web.ViewFunc(func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, "<p>hi</p>"); return err })
	h.Publish(t.Context(), "orders", HTML(view))
	if f := a.next(time.Second); f != "data: <p>hi</p>\n" {
		t.Errorf("HTML frame %q", f)
	}
	if h.Publish(t.Context(), "Bad", Signal("x")) == nil || h.Publish(t.Context(), "orders", Signal("Bad")) == nil {
		t.Error("an invalid topic or event was published")
	}
	if f := a.next(100 * time.Millisecond); f != "" {
		t.Errorf("sent after an invalid publish: %q", f)
	}
}

func TestKeepAlive(t *testing.T) {
	c := testConfig()
	c.KeepAlive = 50 * time.Millisecond
	h := newHub(c, slog.New(slog.DiscardHandler))
	cl := connect(t, serve(t, h, nil), "orders")
	timeout := time.After(time.Second)
	for {
		select {
		case f := <-cl.frames:
			if f == ": keep-alive\n" {
				return
			}
		case <-timeout:
			t.Fatal("no keep-alive")
		}
	}
}

func TestSlowClient(t *testing.T) {
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	h.writeWait = 200 * time.Millisecond
	srv := serve(t, h, nil)
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "GET /events?t=orders HTTP/1.1\r\nHost: x\r\n\r\n") // and never read
	good := connect(t, srv, "orders")
	good.next(time.Second)
	waitStreams(t, h, 2)
	// 300 events of 64 KiB, paced so that a reading client keeps up: the
	// silent one fills its socket, then its buffer, and is closed.
	ev := Event{Data: strings.Repeat("x", 64<<10)}
	go func() {
		for range good.frames {
		}
	}()
	start := time.Now()
	for range 300 {
		h.Publish(t.Context(), "orders", ev)
		time.Sleep(time.Millisecond)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("300 publishes took %v: Publish waited for a client", d)
	}
	waitStreams(t, h, 1)
	if good.ended(10 * time.Millisecond) {
		t.Error("the reading client was closed")
	}
}

func TestMaxStreams(t *testing.T) {
	c := testConfig()
	c.MaxStreams = 2
	h := newHub(c, slog.New(slog.DiscardHandler))
	srv := serve(t, h, nil)
	a := connect(t, srv, "orders")
	connect(t, srv, "orders")
	waitStreams(t, h, 2)
	resp, err := http.Get(srv.URL + "/events?t=orders")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 503 || resp.Header.Get("Retry-After") == "" {
		t.Errorf("third stream: %d %v", resp.StatusCode, resp.Header)
	}
	a.resp.Body.Close()
	waitStreams(t, h, 1)
	if c := connect(t, srv, "orders"); c.resp.StatusCode != 200 {
		t.Errorf("after one left: %d", c.resp.StatusCode)
	}
}

func TestMaxAge(t *testing.T) {
	c := testConfig()
	c.MaxAge = 300 * time.Millisecond
	h := newHub(c, slog.New(slog.DiscardHandler))
	start := time.Now()
	cl := connect(t, serve(t, h, nil), "orders")
	if !cl.ended(2 * time.Second) {
		t.Fatal("the stream outlived max-age")
	}
	if d := time.Since(start); d < 270*time.Millisecond || d > 500*time.Millisecond {
		t.Errorf("ended after %v", d)
	}
}

func TestDeadlinesCleared(t *testing.T) {
	c := testConfig()
	c.MaxAge, c.KeepAlive = 600*time.Millisecond, 50*time.Millisecond
	h := newHub(c, slog.New(slog.DiscardHandler))
	srv := serve(t, h, func(s *http.Server) { s.ReadTimeout, s.WriteTimeout = 100*time.Millisecond, 100*time.Millisecond })
	start := time.Now()
	cl := connect(t, srv, "orders")
	cl.next(time.Second)
	time.Sleep(400 * time.Millisecond)
	h.Publish(t.Context(), "orders", Signal("late"))
	if f := cl.next(time.Second); f != "event: late\ndata: 1\n" {
		t.Fatalf("at 400ms: %q", f)
	}
	if !cl.ended(2*time.Second) || time.Since(start) < 500*time.Millisecond {
		t.Errorf("ended after %v", time.Since(start))
	}
}

func TestClose(t *testing.T) {
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	srv := serve(t, h, nil)
	a, b := connect(t, srv, "orders"), connect(t, srv, "other")
	waitStreams(t, h, 2)
	h.close()
	if !a.ended(time.Second) || !b.ended(time.Second) {
		t.Fatal("streams still open after close")
	}
	waitStreams(t, h, 0)
	resp, err := http.Get(srv.URL + "/events?t=orders")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 503 {
		t.Errorf("after close: %d", resp.StatusCode)
	}
}

func TestClientLeaves(t *testing.T) {
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	c := connect(t, serve(t, h, nil), "orders")
	waitStreams(t, h, 1)
	c.resp.Body.Close()
	waitStreams(t, h, 0)
}
