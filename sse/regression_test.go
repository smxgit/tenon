package sse

import (
	"context"
	"crypto/tls"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/web"
)

// TestHTTP2IdleStream checks that over HTTP/2 an idle stream is not reset
// by the deadline of its last write.
func TestHTTP2IdleStream(t *testing.T) {
	c := testConfig()
	c.KeepAlive, c.MaxAge = 5*time.Second, 10*time.Second
	h := newHub(c, slog.New(slog.DiscardHandler))
	h.writeWait = 200 * time.Millisecond
	r := web.NewRouter(web.RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.GET("/events", func(ctx context.Context, _ web.NoInput) (web.View, error) { return h.Subscribe(ctx, "orders") }, web.Public())
	srv := newTLSServer(r)
	defer func() { h.close(); srv.Close() }()
	client := srv.Client()
	client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	client.Transport.(*http.Transport).ForceAttemptHTTP2 = true
	resp, err := client.Get(srv.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.ProtoMajor != 2 {
		t.Fatalf("proto %s", resp.Proto)
	}
	cl := &client2{frames: make(chan string, 100)}
	go cl.read(resp.Body)
	cl.next(time.Second) // the first frame
	time.Sleep(700 * time.Millisecond)
	h.Publish(t.Context(), "orders", Signal("late"))
	if f := cl.next(time.Second); f != "event: late\ndata: 1\n" {
		t.Fatalf("after an idle time longer than writeWait: %q", f)
	}
}

func TestBurstOfSignals(t *testing.T) {
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	c := connect(t, serve(t, h, nil), "orders")
	c.next(time.Second)
	waitStreams(t, h, 1)
	for range 100 {
		h.Publish(t.Context(), "orders", Signal("s"))
	}
	h.Publish(t.Context(), "orders", Signal("last"))
	got := ""
	for f := c.next(time.Second); f != "" && f != "EOF"; f = c.next(200 * time.Millisecond) {
		got = f
	}
	if got != "event: last\ndata: 1\n" || h.streams() != 1 {
		t.Errorf("after a burst of one signal: last frame %q, streams %d", got, h.streams())
	}
}

func TestTopicHashCollision(t *testing.T) {
	a := Topic("doc", strings.Repeat("a", 200), "y")
	b := Topic("doc", strings.Repeat("a", 76), a[len(a)-32:])
	if a == b {
		t.Errorf("collision: %q", a)
	}
	if !validTopic(a) || len(a) > 128 {
		t.Errorf("hashed topic %q", a)
	}
}

func TestHTMLWithCarriageReturn(t *testing.T) {
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	c := connect(t, serve(t, h, nil), "orders")
	c.next(time.Second)
	waitStreams(t, h, 1)
	v := web.ViewFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, "<p>one\r\ntwo\rthree</p>")
		return err
	})
	if err := h.Publish(t.Context(), "orders", HTML(v)); err != nil {
		t.Fatal(err)
	}
	if f := c.next(time.Second); f != "data: <p>one\ndata: two\ndata: three</p>\n" {
		t.Errorf("frame %q", f)
	}
	if (Event{Data: "a\rb"}).check() == nil {
		t.Error("raw data with \\r accepted")
	}
}

func newTLSServer(h http.Handler) *httptest.Server {
	srv := httptest.NewUnstartedServer(h)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	return srv
}

// client2 reads frames from a body.
type client2 struct{ frames chan string }

func (c *client2) read(body io.Reader) {
	(&client{frames: c.frames}).readFrom(body)
}

func (c *client2) next(d time.Duration) string { return (&client{frames: c.frames}).next(d) }

// A NUL byte or invalid UTF-8 would fail the relay's insert, and with it
// the caller's transaction on PostgreSQL: rendered HTML gets U+FFFD, as
// the HTML parser does, and raw data is refused before any insert.
func TestNULAndInvalidUTF8(t *testing.T) {
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	c := connect(t, serve(t, h, nil), "orders")
	c.next(time.Second)
	waitStreams(t, h, 1)
	v := web.ViewFunc(func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, "a\x00b\xffc"); return err })
	if err := h.Publish(t.Context(), "orders", HTML(v)); err != nil {
		t.Fatal(err)
	}
	if f := c.next(time.Second); f != "data: a\uFFFDb\uFFFDc\n" {
		t.Errorf("frame %q", f)
	}
	for _, data := range []string{"a\x00b", "\xff\xfe"} {
		if (Event{Data: data}).check() == nil {
			t.Errorf("raw data %q accepted", data)
		}
	}
}
