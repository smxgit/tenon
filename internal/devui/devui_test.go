package devui

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeApp answers fixed bodies, or fails when down is set.
type fakeApp struct {
	mu     sync.Mutex
	bodies map[string]string
	down   bool
	posted []string
}

func (f *fakeApp) Get(_ context.Context, path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, errors.New("connection refused")
	}
	b, ok := f.bodies[path]
	if !ok {
		return nil, &StatusError{Code: 404, Body: `{"error":"no database"}`}
	}
	if rest, found := strings.CutPrefix(b, "!404 "); found { // an answer of 404
		return nil, &StatusError{Code: 404, Body: rest}
	}
	return []byte(b), nil
}

func (f *fakeApp) Post(_ context.Context, path string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, errors.New("connection refused")
	}
	f.posted = append(f.posted, path)
	b, ok := f.bodies["POST "+path]
	if !ok {
		return nil, &StatusError{Code: 404, Body: `{"error":"no database"}`}
	}
	return []byte(b), nil
}

func (f *fakeApp) setDown(v bool) { f.mu.Lock(); f.down = v; f.mu.Unlock() }

const (
	routesJSON = `[{"method":"GET","pattern":"/api/hello","access":"public"},{"method":"GET","pattern":"/x/<script>","access":"role admin","html":true}]`
	configJSON = `[{"key":"datasource.url","value":"******","origin":"env TENON_DATASOURCE_URL","secret":true},{"key":"site.name","value":"Notes","origin":"application.yaml:3:9"}]`
)

func newUI(t *testing.T, app App) *UI {
	t.Helper()
	if app == nil {
		app = &fakeApp{bodies: map[string]string{"routes": routesJSON, "config": configJSON}}
	}
	return New(Options{Name: "notes", Profile: "dev", Addr: "localhost:8080", App: app})
}

// do sends a request as a browser on the same machine would.
func do(u *UI, method, path string, form url.Values, hdr ...string) *http.Response {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, "http://localhost:8080"+path, body)
	r.RemoteAddr = "127.0.0.1:50000"
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "RemoteAddr" {
			r.RemoteAddr = hdr[i+1]
			continue
		}
		r.Header.Set(hdr[i], hdr[i+1])
		if hdr[i] == "Host" {
			r.Host = hdr[i+1]
		}
	}
	w := httptest.NewRecorder()
	u.ServeHTTP(w, r)
	return w.Result()
}

func text(t *testing.T, res *http.Response) string {
	t.Helper()
	b, _ := io.ReadAll(res.Body)
	return string(b)
}

func TestGuard(t *testing.T) {
	u := newUI(t, nil)
	tok := url.Values{"token": {u.token}}
	for _, c := range []struct {
		name   string
		method string
		form   url.Values
		hdr    []string
		want   int
	}{
		{"loopback GET", "GET", nil, nil, 200},
		{"remote client", "GET", nil, []string{"RemoteAddr", "192.0.2.7:4000"}, 403},
		{"rebinding host", "GET", nil, []string{"Host", "evil.example:8080"}, 403},
		{"other port", "GET", nil, []string{"Host", "localhost:9999"}, 403},
		{"ipv6 loopback", "GET", nil, []string{"Host", "[::1]:8080", "RemoteAddr", "[::1]:5000"}, 200},
		{"post without token", "POST", url.Values{}, []string{"Sec-Fetch-Site", "same-origin"}, 403},
		{"post cross-site", "POST", tok, []string{"Sec-Fetch-Site", "cross-site"}, 403},
		{"post foreign origin", "POST", tok, []string{"Origin", "http://evil.example"}, 403},
		{"post same-origin", "POST", tok, []string{"Sec-Fetch-Site", "same-origin"}, 404},
	} {
		path := "/_tenon/routes"
		if c.method == "POST" {
			path = "/_tenon/nothing"
		}
		if res := do(u, c.method, path, c.form, c.hdr...); res.StatusCode != c.want {
			t.Errorf("%s: %d, want %d", c.name, res.StatusCode, c.want)
		}
	}
}

func TestRoutesPage(t *testing.T) {
	body := text(t, do(newUI(t, nil), "GET", "/_tenon/routes", nil))
	for _, want := range []string{"/api/hello", "public", "/x/&lt;script&gt;", "role admin"} {
		if !strings.Contains(body, want) {
			t.Errorf("routes page lacks %q", want)
		}
	}
	if strings.Contains(body, "<script>") {
		t.Error("pattern not escaped")
	}
}

func TestConfigPage(t *testing.T) {
	body := text(t, do(newUI(t, nil), "GET", "/_tenon/config", nil))
	for _, want := range []string{"datasource.url", "******", "env TENON_DATASOURCE_URL", "application.yaml:3:9", "Notes"} {
		if !strings.Contains(body, want) {
			t.Errorf("config page lacks %q", want)
		}
	}
}

func TestSecretMaskedEvenIfSent(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{"config": `[{"key":"k","value":"hunter2","origin":"o","secret":true}]`}}
	if body := text(t, do(newUI(t, app), "GET", "/_tenon/config", nil)); strings.Contains(body, "hunter2") {
		t.Error("secret value shown")
	}
}

func TestStale(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{"routes": routesJSON, "config": configJSON}}
	u := newUI(t, app)
	do(u, "GET", "/_tenon/routes", nil)
	app.setDown(true)
	res := do(u, "GET", "/_tenon/routes", nil)
	body := text(t, res)
	if res.StatusCode != 200 || !strings.Contains(body, "Application not reachable: showing data from") || !strings.Contains(body, "/api/hello") {
		t.Errorf("stale page = %d\n%s", res.StatusCode, body)
	}
	fresh := newUI(t, app)
	res = do(fresh, "GET", "/_tenon/config", nil)
	if body := text(t, res); res.StatusCode != 200 || !strings.Contains(body, "Application not reachable") {
		t.Errorf("never reached = %d\n%s", res.StatusCode, body)
	}
}

func TestOverview(t *testing.T) {
	body := text(t, do(newUI(t, nil), "GET", "/_tenon/", nil))
	for _, want := range []string{"notes", "dev", "2 routes", "2 configuration keys"} {
		if !strings.Contains(body, want) {
			t.Errorf("overview lacks %q", want)
		}
	}
	if res := do(newUI(t, nil), "GET", "/_tenon", nil); res.StatusCode != 200 {
		t.Errorf("/_tenon = %d", res.StatusCode)
	}
}

func TestBuildBadge(t *testing.T) {
	u := newUI(t, nil)
	if body := text(t, do(u, "GET", "/_tenon/", nil)); !strings.Contains(body, "Building") {
		t.Error("no initial state")
	}
	u.SetBuild(BuildState{OK: true, Took: 820 * time.Millisecond, At: time.Now()})
	if body := text(t, do(u, "GET", "/_tenon/", nil)); !strings.Contains(body, "Build ok · 0.8 s") {
		t.Error("no ok badge")
	}
	u.SetBuild(BuildState{OK: false, Title: "Build failed: main.go:4", At: time.Now()})
	if body := text(t, do(u, "GET", "/_tenon/", nil)); !strings.Contains(body, "Build failed: main.go:4") {
		t.Error("no failure badge")
	}
}

func TestEventsStream(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil)
	u := New(Options{Name: "notes", Addr: srv.Listener.Addr().String(), App: &fakeApp{}})
	srv.Config.Handler = u
	srv.Start()
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/_tenon/ui/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Scan() // the first line tells the client it is connected
	u.SetBuild(BuildState{OK: true})
	for sc.Scan() {
		if sc.Text() == "event: state" {
			return
		}
	}
	t.Fatal("no state event")
}

func TestSecurityHeaders(t *testing.T) {
	res := do(newUI(t, nil), "GET", "/_tenon/", nil)
	h := res.Header
	if h.Get("Content-Security-Policy") != "default-src 'self'; frame-ancestors 'none'" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", h)
	}
}

func TestStaticAssets(t *testing.T) {
	u := newUI(t, nil)
	for path, ct := range map[string]string{"/_tenon/ui/app.css": "text/css", "/_tenon/ui/live.js": "text/javascript"} {
		res := do(u, "GET", path, nil)
		if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), ct) {
			t.Errorf("%s = %d %s", path, res.StatusCode, res.Header.Get("Content-Type"))
		}
	}
}
