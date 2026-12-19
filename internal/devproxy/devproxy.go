// Package devproxy is the stable front of dev mode. The browser talks to it
// while application instances come and go behind it on unix sockets. It
// injects a reload script into HTML pages, streams reload events, and shows
// a problem page (build error, crash) until the next good build.
package devproxy

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/smxgit/tenon/internal/devbuild"
)

// Paths served by the proxy itself.
const (
	ScriptPath = "/_tenon/reload.js"
	EventsPath = "/_tenon/events"
)

// maxInject is the largest HTML body that gets the reload script; larger
// bodies pass through unchanged.
const maxInject = 8 << 20

//go:embed reload.js
var reloadJS []byte

var scriptTag = []byte(`<script src="` + ScriptPath + `"></script>`)

// Proxy forwards requests to the current application instance.
type Proxy struct {
	log     *slog.Logger
	backend atomic.Pointer[backend]
	problem atomic.Pointer[[]byte] // rendered problem page, nil when healthy
	ui      atomic.Pointer[http.Handler]

	mu      sync.Mutex
	gen     uint64
	clients map[chan event]struct{}
}

type backend struct {
	socket string
	rp     *httputil.ReverseProxy
	tr     *http.Transport
}

type event struct {
	name string
	gen  uint64
}

// New returns a proxy with no backend: it answers with a waiting page
// until SetBackend is called.
func New(log *slog.Logger) *Proxy {
	return &Proxy{log: log, clients: make(map[chan event]struct{})}
}

// UIPrefix is the path under which the proxy serves the Dev UI.
const UIPrefix = "/_tenon"

// SetUI serves every path under /_tenon other than the reload script and
// events with h. Without a UI those paths answer 404.
func (p *Proxy) SetUI(h http.Handler) { p.ui.Store(&h) }

// SetBackend sends new requests to the application listening on the unix
// socket path. Requests in flight finish on the previous instance.
func (p *Proxy) SetBackend(socket string) {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		},
		MaxIdleConnsPerHost: 16,
		IdleConnTimeout:     30 * time.Second,
		DisableCompression:  true,
	}
	b := &backend{socket: socket, tr: tr}
	b.rp = &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(&url.URL{Scheme: "http", Host: "app"})
			// The application sees the browser's host, so same-origin
			// checks and absolute URLs behave as without the proxy.
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			// Uncompressed, so that HTML gets the reload script.
			pr.Out.Header.Del("Accept-Encoding")
		},
		Transport:      tr,
		FlushInterval:  -1, // stream server-sent events and long responses
		ModifyResponse: inject,
		ErrorHandler:   p.backendError,
		ErrorLog:       slog.NewLogLogger(p.log.Handler(), slog.LevelDebug),
	}
	if old := p.backend.Swap(b); old != nil {
		old.tr.CloseIdleConnections()
	}
}

// Backend returns the socket of the current instance, or "".
func (p *Proxy) Backend() string {
	if b := p.backend.Load(); b != nil {
		return b.socket
	}
	return ""
}

// Problem describes why the application cannot show the latest code.
type Problem struct {
	Title  string // "Build failed", "Application exited"…
	Step   string // "go build", "templ generate", "start"…
	Diags  []devbuild.Diagnostic
	Output string
}

// FromBuildError makes a Problem from a failed build step.
func FromBuildError(e *devbuild.Error) *Problem {
	return &Problem{Title: "Build failed", Step: e.Step, Diags: e.Diags, Output: e.Output}
}

// SetProblem shows pr to browsers instead of the application, or clears the
// problem when pr is nil. root, if set, is used to read source excerpts.
// Browsers are told to reload either way.
func (p *Proxy) SetProblem(pr *Problem, root *os.Root) {
	if pr == nil {
		p.problem.Store(nil)
		return
	}
	page := renderProblem(pr, root)
	p.problem.Store(&page)
	p.Reload()
}

// Reload tells every connected browser to reload the page.
func (p *Proxy) Reload() { p.broadcast("reload") }

// ReloadCSS tells every connected browser to refetch its stylesheets.
func (p *Proxy) ReloadCSS() { p.broadcast("css") }

func (p *Proxy) broadcast(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gen++
	for c := range p.clients {
		select {
		case c <- event{name, p.gen}:
		default: // a slow client gets the generation on reconnect
		}
	}
}

// ServeHTTP serves the proxy's own paths, the problem page, or forwards.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case ScriptPath:
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(reloadJS)
		return
	case EventsPath:
		p.events(w, r)
		return
	}
	if r.URL.Path == UIPrefix || strings.HasPrefix(r.URL.Path, UIPrefix+"/") {
		if h := p.ui.Load(); h != nil {
			(*h).ServeHTTP(w, r)
			return
		}
		http.NotFound(w, r)
		return
	}
	if page := p.problem.Load(); page != nil {
		if r.Header.Get("HX-Request") == "true" {
			// Let htmx load the whole page, which shows the problem.
			w.Header().Set("HX-Refresh", "true")
			w.WriteHeader(http.StatusOK)
			return
		}
		if isNavigation(r) || p.backend.Load() == nil {
			writePage(w, http.StatusInternalServerError, *page)
			return
		}
	}
	b := p.backend.Load()
	if b == nil {
		writePage(w, http.StatusServiceUnavailable, waitingPage)
		return
	}
	b.rp.ServeHTTP(w, r)
}

// isNavigation reports a browser loading a page, as opposed to an asset,
// a fetch or an API call: those keep reaching the previous instance.
func isNavigation(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	if dest := r.Header.Get("Sec-Fetch-Dest"); dest != "" {
		return dest == "document"
	}
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

// events streams reload events. The first event, hello, carries the current
// generation so that a browser that missed events while disconnected
// reloads on reconnect.
func (p *Proxy) events(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	c := make(chan event, 1)
	p.mu.Lock()
	gen := p.gen
	p.clients[c] = struct{}{}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		delete(p.clients, c)
		p.mu.Unlock()
	}()
	fmt.Fprintf(w, "retry: 300\nevent: hello\ndata: %d\n\n", gen)
	if rc.Flush() != nil {
		return
	}
	keep := time.NewTicker(15 * time.Second)
	defer keep.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-c:
			fmt.Fprintf(w, "event: %s\ndata: %d\n\n", ev.name, ev.gen)
		case <-keep.C:
			io.WriteString(w, ": keep-alive\n\n")
		}
		if rc.Flush() != nil {
			return
		}
	}
}

// backendError answers when the instance cannot be reached.
func (p *Proxy) backendError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	p.log.Warn("dev proxy: application unreachable", "path", r.URL.Path, "err", err)
	if isNavigation(r) {
		writePage(w, http.StatusBadGateway, renderProblem(&Problem{
			Title: "Application unreachable", Step: "proxy", Output: err.Error(),
		}, nil))
		return
	}
	http.Error(w, "dev proxy: application unreachable", http.StatusBadGateway)
}

// inject inserts the reload script before the last </body> of an
// uncompressed HTML response.
func inject(resp *http.Response) error {
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") ||
		resp.Header.Get("Content-Encoding") != "" ||
		resp.Request.Header.Get("HX-Request") == "true" && resp.Request.Header.Get("HX-Request-Type") != "full" ||
		resp.Request.Method == http.MethodHead ||
		resp.ContentLength > maxInject {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxInject+1))
	if err != nil {
		return err
	}
	if len(body) > maxInject {
		resp.Body = struct {
			io.Reader
			io.Closer
		}{io.MultiReader(bytes.NewReader(body), resp.Body), resp.Body}
		return nil
	}
	resp.Body.Close()
	if i := lastIndexFold(body, []byte("</body>")); i >= 0 {
		body = append(body[:i:i], append(append([]byte{}, scriptTag...), body[i:]...)...)
		resp.Header.Del("ETag")
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}

// lastIndexFold is bytes.LastIndex ignoring ASCII case.
func lastIndexFold(s, sep []byte) int {
	for i := len(s) - len(sep); i >= 0; i-- {
		if bytes.EqualFold(s[i:i+len(sep)], sep) {
			return i
		}
	}
	return -1
}

func writePage(w http.ResponseWriter, status int, page []byte) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(page)
}

var waitingPage = mustRender(pageTmpl, pageData{Title: "Starting", Waiting: true})

//go:embed page.html
var pageHTML string

var pageTmpl = template.Must(template.New("page").Parse(pageHTML))

type pageData struct {
	Title   string
	Step    string
	Waiting bool
	Diags   []diagView
	Output  string
	Script  string
}

type diagView struct {
	devbuild.Diagnostic
	Lines []devbuild.Line
}

func renderProblem(pr *Problem, root *os.Root) []byte {
	d := pageData{Title: pr.Title, Step: pr.Step, Output: pr.Output}
	for i, diag := range pr.Diags {
		v := diagView{Diagnostic: diag}
		if root != nil && i < 10 {
			v.Lines = devbuild.Excerpt(root, diag, 3)
		}
		d.Diags = append(d.Diags, v)
	}
	return mustRender(pageTmpl, d)
}

func mustRender(t *template.Template, d pageData) []byte {
	d.Script = ScriptPath
	var buf bytes.Buffer
	if err := t.Execute(&buf, d); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
