// Package devui is the Dev UI that tenon dev serves at /_tenon/: pages
// about the running application, read from its dev API, with the build
// state always visible. Only the machine running tenon dev reaches it.
package devui

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/smxgit/tenon/internal/devmail"
	"github.com/smxgit/tenon/internal/devtest"
)

//go:embed templates static
var files embed.FS

// Options configure the Dev UI.
type Options struct {
	// Name is the application's name, shown in the top bar.
	Name string
	// Profile is the active profiles, as TENON_PROFILE sets them.
	Profile string
	// Addr is the proxy's address, host:port: requests must name one of
	// the loopback hosts with this port.
	Addr string
	// Dir and Pkg are the project directory and its main package.
	Dir, Pkg string
	// App is the dev API of the running instance.
	App App
	// Audit runs the audit and returns its report; nil when unavailable.
	Audit func(ctx context.Context) (string, error)
	// RunAll starts a run of every test; nil: no Run all button.
	RunAll func()
	// Editor is the URL that opens a file in the editor, with {file} (an
	// absolute path) and {line}; "" means VS Code.
	Editor string
	// Module is the module path, which maps the files of coverage
	// profiles to the project directory.
	Module string
}

// BuildState is the result of the last build and restart.
type BuildState struct {
	// OK reports a build that runs.
	OK bool
	// Title says what failed, when OK is false.
	Title string
	// Took is how long the build and restart took.
	Took time.Duration
	// At is when it finished.
	At time.Time
}

// UI serves the Dev UI. It is safe for concurrent use.
type UI struct {
	o     Options
	port  string
	token string
	pages map[string]*template.Template
	mux   *http.ServeMux
	cache cache

	mu      sync.Mutex
	build   *BuildState
	clients map[chan string]struct{} // each gets the names of events
	tests   TestState
	inbox   devmail.Inbox
	known   map[string]devtest.Package // latest result of each package
	lastRun *devtest.Result

	auditMu sync.Mutex
	audit   auditRun
}

// auditRun is the last audit the page ran.
type auditRun struct {
	Running bool
	Report  string
	Err     string
	At      time.Time
}

// New returns the Dev UI described by o.
func New(o Options) *UI {
	_, port, _ := net.SplitHostPort(o.Addr)
	b := make([]byte, 32)
	rand.Read(b)
	u := &UI{
		o: o, port: port, token: hex.EncodeToString(b),
		pages:   parsePages(),
		clients: make(map[chan string]struct{}),
		cache:   cache{app: o.App, last: make(map[string]entry)},
	}
	u.mux = u.routes()
	return u
}

// ServeHTTP checks that the request comes from this machine, then serves
// the page.
func (u *UI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	if msg := u.refuse(r); msg != "" {
		http.Error(w, msg, http.StatusForbidden)
		return
	}
	u.mux.ServeHTTP(w, r)
}

// SetBuild records the state of the last build and tells open pages.
func (u *UI) SetBuild(s BuildState) {
	u.mu.Lock()
	u.build = &s
	u.mu.Unlock()
	u.notify()
}

// notify tells open pages that the state changed: each reloads.
func (u *UI) notify() { u.send("state") }

// send sends the event name to open pages, without waiting for slow ones.
func (u *UI) send(name string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	for c := range u.clients {
		select {
		case c <- name:
		default:
		}
	}
}

func (u *UI) buildState() *BuildState {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.build
}

// events streams "state" each time the state changes, which reloads every
// page, and "jobs" when the application's jobs change, which reloads the
// Jobs pages.
func (u *UI) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	c := make(chan string, 2)
	u.mu.Lock()
	u.clients[c] = struct{}{}
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		delete(u.clients, c)
		u.mu.Unlock()
	}()
	io.WriteString(w, "retry: 1000\n\n")
	if rc.Flush() != nil {
		return
	}
	keep := time.NewTicker(15 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case name := <-c:
			io.WriteString(w, "event: "+name+"\ndata: 1\n\n")
		case <-keep.C:
			io.WriteString(w, ": keep-alive\n\n")
		}
		if rc.Flush() != nil {
			return
		}
	}
}

// static serves an embedded file with its type.
func static(name, ctype string) http.HandlerFunc {
	b, err := fs.ReadFile(files, "static/"+name)
	if err != nil {
		panic(fmt.Sprintf("devui: %v", err))
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ctype)
		w.Write(b)
	}
}
