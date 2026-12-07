package devmail

import (
	"fmt"
	"slices"
	"sync"
	"time"
)

const (
	maxMessages = 200
	maxTotal    = 100 << 20
)

// Inbox keeps the latest messages: at most 200, and 100 MiB of raw
// messages, the oldest dropped first. It is safe for concurrent use.
type Inbox struct {
	mu       sync.Mutex
	msgs     []Message // oldest first
	next     int
	total    int
	maxTotal int // 0: maxTotal; tests set it
}

// Add keeps m, with an ID and the time it arrived, and returns it.
func (in *Inbox) Add(m Message) Message {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.next++
	m.ID, m.At = fmt.Sprintf("m%d", in.next), time.Now()
	in.msgs = append(in.msgs, m)
	in.total += len(m.Raw)
	limit := in.maxTotal
	if limit == 0 {
		limit = maxTotal
	}
	for len(in.msgs) > maxMessages || in.total > limit && len(in.msgs) > 1 {
		in.total -= len(in.msgs[0].Raw)
		in.msgs[0] = Message{}
		in.msgs = in.msgs[1:]
	}
	return m
}

// Len returns the number of messages.
func (in *Inbox) Len() int {
	in.mu.Lock()
	defer in.mu.Unlock()
	return len(in.msgs)
}

// List returns the messages, newest first, without their raw bytes, HTML
// or attachment data.
func (in *Inbox) List() []Message {
	in.mu.Lock()
	defer in.mu.Unlock()
	out := make([]Message, 0, len(in.msgs))
	for _, m := range slices.Backward(in.msgs) {
		m.Raw, m.HTML = nil, ""
		atts := make([]Attachment, len(m.Attachments))
		for i, a := range m.Attachments {
			a.Data = nil
			atts[i] = a
		}
		m.Attachments = atts
		out = append(out, m)
	}
	return out
}

// Get returns the message id.
func (in *Inbox) Get(id string) (Message, bool) {
	in.mu.Lock()
	defer in.mu.Unlock()
	for _, m := range in.msgs {
		if m.ID == id {
			return m, true
		}
	}
	return Message{}, false
}

// Clear drops every message.
func (in *Inbox) Clear() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.msgs, in.total = nil, 0
}
