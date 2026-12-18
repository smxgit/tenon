package sse

import (
	"bytes"
	"strings"
	"testing"
)

func TestWriteEvent(t *testing.T) {
	for _, c := range []struct {
		e    Event
		want string
	}{
		{Signal("orders-changed"), "event: orders-changed\ndata: 1\n\n"},
		{Event{Data: "a\nb"}, "data: a\ndata: b\n\n"},
		{Event{Data: ""}, "data: \n\n"},
	} {
		var b bytes.Buffer
		if err := writeEvent(&b, c.e); err != nil || b.String() != c.want {
			t.Errorf("writeEvent(%+v) = %q, %v", c.e, b.String(), err)
		}
	}
	var b bytes.Buffer
	writeEvent(&b, Event{Data: "x\n\nevent: evil\ndata: y"})
	for _, line := range strings.Split(strings.TrimSuffix(b.String(), "\n\n"), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			t.Errorf("injected line %q in %q", line, b.String())
		}
	}
}

func TestEventCheck(t *testing.T) {
	for _, n := range []string{"", "a-b_c"} {
		if err := (Event{Name: n}).check(); err != nil {
			t.Errorf("name %q: %v", n, err)
		}
	}
	for _, n := range []string{"A", "a b", "a\nb", strings.Repeat("a", 65)} {
		if (Event{Name: n}).check() == nil {
			t.Errorf("name %q accepted", n)
		}
	}
	if (Event{Data: "a\rb"}).check() == nil {
		t.Error("data with \\r accepted")
	}
	if (Event{Data: strings.Repeat("a", 65537)}).check() == nil {
		t.Error("65 537 bytes accepted")
	}
	if err := (Event{Data: strings.Repeat("a", 65536)}).check(); err != nil {
		t.Errorf("65 536 bytes: %v", err)
	}
}
