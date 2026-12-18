package sse

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/smxgit/tenon/web"
)

// maxData is the largest event data, once rendered.
const maxData = 64 << 10

// Event is a message to the pages subscribed to a topic. An unnamed event
// (Name empty) is HTML that htmx swaps into the connecting element's
// target; a named one dispatches a DOM event of that name, which a page
// uses as hx-trigger="name from:body" or hx-on:name. Names are
// [a-z0-9_-], 1 to 64 bytes; Data holds no carriage return and at most
// 64 KiB.
type Event struct {
	Name, Data string
	view       web.View // rendered by Publish
}

// HTML returns an unnamed event whose data is v, rendered once by Publish
// with its context and sent as is to every subscriber: per-user content
// goes to a per-user topic.
func HTML(v web.View) Event { return Event{view: v} }

// Signal returns a named event with no meaningful data: the page reloads
// what it needs, with its own user's rights.
func Signal(name string) Event { return Event{Name: name, Data: "1"} }

// check reports whether e can be sent.
func (e Event) check() error {
	if len(e.Name) > 64 {
		return fmt.Errorf("sse: event name %q longer than 64 bytes", e.Name)
	}
	for i := range len(e.Name) {
		if c := e.Name[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return fmt.Errorf("sse: event name %q: want [a-z0-9_-]", e.Name)
		}
	}
	if strings.ContainsRune(e.Data, '\r') {
		return errors.New("sse: event data holds a carriage return")
	}
	if strings.ContainsRune(e.Data, 0) || !utf8.ValidString(e.Data) {
		return errors.New("sse: event data holds a NUL byte or invalid UTF-8")
	}
	if len(e.Data) > maxData {
		return fmt.Errorf("sse: event data of %d bytes, more than 64 KiB", len(e.Data))
	}
	return nil
}

// writeEvent writes e in the text/event-stream format: each line of its
// data on its own data: field, so no line of it can start another field.
func writeEvent(w io.Writer, e Event) error {
	var b strings.Builder
	if e.Name != "" {
		b.WriteString("event: " + e.Name + "\n")
	}
	for line := range strings.SplitSeq(e.Data, "\n") {
		b.WriteString("data: " + line + "\n")
	}
	b.WriteByte('\n')
	_, err := io.WriteString(w, b.String())
	return err
}
