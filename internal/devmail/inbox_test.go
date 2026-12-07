package devmail

import (
	"fmt"
	"testing"
)

func TestInbox(t *testing.T) {
	var in Inbox
	a := in.Add(Parse("a@x.test", nil, []byte("Subject: one\r\n\r\nx")))
	b := in.Add(Parse("a@x.test", nil, []byte("Subject: two\r\n\r\ny")))
	if a.ID == b.ID || a.At.IsZero() {
		t.Errorf("ids %q %q", a.ID, b.ID)
	}
	list := in.List()
	if len(list) != 2 || list[0].Subject != "two" || list[0].Raw != nil {
		t.Errorf("list %+v", list)
	}
	if m, ok := in.Get(a.ID); !ok || m.Subject != "one" || m.Raw == nil {
		t.Errorf("get %+v %v", m, ok)
	}
	if _, ok := in.Get("nope"); ok {
		t.Error("got nope")
	}
	in.Clear()
	if len(in.List()) != 0 {
		t.Error("not cleared")
	}
}

func TestInboxCaps(t *testing.T) {
	var in Inbox
	for i := range maxMessages + 5 {
		in.Add(Parse("", nil, fmt.Appendf(nil, "Subject: %d\r\n\r\nx", i)))
	}
	list := in.List()
	if len(list) != maxMessages || list[0].Subject != fmt.Sprint(maxMessages+4) || list[len(list)-1].Subject != "5" {
		t.Errorf("%d kept, newest %q oldest %q", len(list), list[0].Subject, list[len(list)-1].Subject)
	}
	in = Inbox{maxTotal: 3 << 20}
	big := make([]byte, 1<<20)
	for i := range 4 {
		in.Add(Parse("", nil, append(fmt.Appendf(nil, "Subject: %d\r\n\r\n", i), big...)))
	}
	list = in.List()
	if len(list) != 2 || list[0].Subject != "3" {
		t.Errorf("total cap: %d kept", len(list))
	}
}

func TestInboxLen(t *testing.T) {
	var in Inbox
	if in.Len() != 0 {
		t.Fatal("empty inbox has messages")
	}
	in.Add(Parse("a@x.test", []string{"b@y.test"}, []byte("Subject: s\r\n\r\nx")))
	in.Add(Parse("a@x.test", []string{"b@y.test"}, []byte("Subject: t\r\n\r\nx")))
	if in.Len() != 2 {
		t.Errorf("Len = %d", in.Len())
	}
	in.Clear()
	if in.Len() != 0 {
		t.Errorf("Len after Clear = %d", in.Len())
	}
}
