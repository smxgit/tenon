package devhook

import (
	"context"
	"testing"
)

func TestDisabledHooksAreNoOps(t *testing.T) {
	enabled.Store(false)
	app := new(int)
	SetCapture(app, func(context.Context, string, []string, []byte) error { return nil })
	SetMail(app, MailSource{Names: func() []string { return nil }})
	if Capture(app) != nil || Mail(app).Names != nil {
		t.Error("hooks set while disabled")
	}
}

func TestHooksPerApp(t *testing.T) {
	Enable()
	t.Cleanup(func() { enabled.Store(false) })
	a, b := new(int), new(int)
	called := ""
	SetCapture(a, func(context.Context, string, []string, []byte) error { called = "a"; return nil })
	if Capture(b) != nil {
		t.Error("b got a's capture")
	}
	Capture(a)(context.Background(), "", nil, nil)
	if called != "a" {
		t.Error("capture not called")
	}
	SetMail(a, MailSource{Names: func() []string { return []string{"welcome"} }})
	if got := Mail(a).Names(); len(got) != 1 {
		t.Errorf("names %v", got)
	}
	Forget(a)
	if Capture(a) != nil || Mail(a).Names != nil {
		t.Error("Forget kept hooks")
	}
}
