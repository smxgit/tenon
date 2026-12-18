package sse

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

// fakeTransport records what the hub publishes through it.
type fakeTransport struct {
	err     error
	topics  []string
	events  []Event
	deliver []func()
}

func (f *fakeTransport) Publish(_ context.Context, topic string, e Event, deliver func()) error {
	if f.err != nil {
		return f.err
	}
	f.topics, f.events, f.deliver = append(f.topics, topic), append(f.events, e), append(f.deliver, deliver)
	return nil
}

func subscribed(t *testing.T) (*Hub, *client) {
	t.Helper()
	h := newHub(testConfig(), slog.New(slog.DiscardHandler))
	c := connect(t, serve(t, h, nil), "orders")
	c.next(time.Second)
	waitStreams(t, h, 1)
	return h, c
}

func TestTransportPublish(t *testing.T) {
	h, c := subscribed(t)
	f := &fakeTransport{}
	h.SetTransport(f)
	if err := h.Publish(t.Context(), "orders", Signal("changed")); err != nil {
		t.Fatal(err)
	}
	if len(f.events) != 1 || f.topics[0] != "orders" || f.events[0].Name != "changed" || f.events[0].Data != "1" {
		t.Fatalf("transport got %v %+v", f.topics, f.events)
	}
	if fr := c.next(100 * time.Millisecond); fr != "" {
		t.Fatalf("delivered before the transport's deliver: %q", fr)
	}
	f.deliver[0]()
	if fr := c.next(time.Second); fr != "event: changed\ndata: 1\n" {
		t.Errorf("frame %q", fr)
	}
}

func TestTransportError(t *testing.T) {
	h, c := subscribed(t)
	h.SetTransport(&fakeTransport{err: errors.New("down")})
	err := h.Publish(t.Context(), "orders", Signal("changed"))
	if err == nil || !strings.Contains(err.Error(), "sse: relay: down") {
		t.Fatalf("err = %v", err)
	}
	if fr := c.next(100 * time.Millisecond); fr != "" {
		t.Errorf("delivered: %q", fr)
	}
}

func TestReceive(t *testing.T) {
	h, c := subscribed(t)
	receive := h.SetTransport(&fakeTransport{})
	receive("Bad Topic", Signal("x"))
	receive("orders", Event{Name: "a\nb", Data: "1"})
	receive("orders", Event{Data: strings.Repeat("a", 64<<10+1)})
	receive("orders", Signal("x"))
	if fr := c.next(time.Second); fr != "event: x\ndata: 1\n" {
		t.Errorf("frame %q", fr)
	}
}

func TestSetTransportTwice(t *testing.T) {
	h := newHub(testConfig(), nil)
	h.SetTransport(&fakeTransport{})
	defer func() {
		if recover() == nil {
			t.Error("no panic")
		}
	}()
	h.SetTransport(&fakeTransport{})
}
