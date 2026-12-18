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

func TestJobsHooks(t *testing.T) {
	enabled.Store(false)
	app := new(int)
	SetJobs(app, JobsSource{Stats: func(context.Context) (map[string]map[string]int, error) { return nil, nil }})
	SetJobsChanged(app, func() {})
	if Jobs(app).Stats != nil || JobsChanged(app) != nil {
		t.Error("jobs hooks set while disabled")
	}
	Enable()
	t.Cleanup(func() { enabled.Store(false) })
	a, b := new(int), new(int)
	n := 0
	SetJobs(a, JobsSource{Stats: func(context.Context) (map[string]map[string]int, error) { return nil, nil }})
	SetJobsChanged(a, func() { n++ })
	if Jobs(b).Stats != nil || JobsChanged(b) != nil {
		t.Error("b got a's jobs hooks")
	}
	JobsChanged(a)()
	if Jobs(a).Stats == nil || n != 1 {
		t.Errorf("a's hooks: %v, %d", Jobs(a).Stats != nil, n)
	}
	Forget(a)
	if Jobs(a).Stats != nil || JobsChanged(a) != nil {
		t.Error("Forget kept jobs hooks")
	}
}
