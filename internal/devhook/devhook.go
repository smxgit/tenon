// Package devhook lets modules reach tenon dev without holding dev code:
// a dev build (tag tenondev) enables it and sets the hooks of each
// application, which modules read while installing. In other builds it
// stays disabled and every hook is nil.
package devhook

import (
	"context"
	"sync"
	"sync/atomic"
)

var enabled atomic.Bool

// Enable turns the hooks on; dev builds call it at init.
func Enable() { enabled.Store(true) }

// CaptureFunc takes an e-mail instead of sending it: the envelope and the
// exact bytes the mailer would send.
type CaptureFunc func(ctx context.Context, from string, to []string, raw []byte) error

// Preview is a template rendered with its sample data.
type Preview struct {
	Name, Subject, HTML, Text string
	// Error is why it could not be rendered, "" if it was.
	Error string
}

// MailSource is what the mail module shows the Dev UI.
type MailSource struct {
	// Names lists the templates.
	Names func() []string
	// Render renders a template with its sample data; false if there is
	// no template of that name.
	Render func(name string) (Preview, bool)
}

type hooks struct {
	capture CaptureFunc
	mail    MailSource
}

var (
	mu   sync.Mutex
	apps = map[any]*hooks{}
)

func get(app any) *hooks {
	h := apps[app]
	if h == nil {
		h = &hooks{}
		apps[app] = h
	}
	return h
}

// SetCapture sets the capture of app's e-mail; a no-op when disabled.
func SetCapture(app any, f CaptureFunc) {
	if !enabled.Load() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	get(app).capture = f
}

// Capture returns the capture of app's e-mail, nil for none.
func Capture(app any) CaptureFunc {
	mu.Lock()
	defer mu.Unlock()
	if h := apps[app]; h != nil {
		return h.capture
	}
	return nil
}

// SetMail sets the templates of app's mail module; a no-op when disabled.
func SetMail(app any, s MailSource) {
	if !enabled.Load() {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	get(app).mail = s
}

// Mail returns the templates of app's mail module; zero for none.
func Mail(app any) MailSource {
	mu.Lock()
	defer mu.Unlock()
	if h := apps[app]; h != nil {
		return h.mail
	}
	return MailSource{}
}

// Forget drops the hooks of app, when it stops.
func Forget(app any) {
	mu.Lock()
	defer mu.Unlock()
	delete(apps, app)
}
