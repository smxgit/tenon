package devproxy

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/devbuild"
)

// unixServer serves h on a unix socket and returns its path. macOS limits
// socket paths to 104 bytes, so the directory comes from os.MkdirTemp.
func unixServer(t *testing.T, h http.Handler) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "tn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "app.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock
}

func newProxy(t *testing.T) (*Proxy, *httptest.Server) {
	p := New(slog.New(slog.DiscardHandler))
	ts := httptest.NewServer(p)
	t.Cleanup(ts.Close)
	return p, ts
}

func get(t *testing.T, url string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] != "" {
			req.Header.Set(hdr[i], hdr[i+1])
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

const page = "<!doctype html><html><body><h1>v1</h1></BODY></html>"

func app(version string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("ETag", `"x"`)
		io.WriteString(w, strings.Replace(page, "v1", version, 1))
	})
	mux.HandleFunc("/fragment", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<li>item</li></body>")
	})
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"host":"`+r.Host+`","xff":"`+r.Header.Get("X-Forwarded-Host")+`"}`)
	})
	mux.HandleFunc("/gz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Encoding", "gzip")
		io.WriteString(w, "not really gzip </body>")
	})
	return mux
}

func TestForwardAndInject(t *testing.T) {
	p, ts := newProxy(t)

	resp, body := get(t, ts.URL+"/", "Accept", "text/html")
	if resp.StatusCode != 503 || !strings.Contains(body, "Starting") || !strings.Contains(body, ScriptPath) {
		t.Fatalf("no backend: %d %q", resp.StatusCode, body)
	}

	p.SetBackend(unixServer(t, app("v1")))
	resp, body = get(t, ts.URL+"/")
	want := `<!doctype html><html><body><h1>v1</h1><script src="/_tenon/reload.js"></script></BODY></html>`
	if body != want {
		t.Fatalf("body = %q", body)
	}
	if resp.ContentLength != int64(len(want)) || resp.Header.Get("ETag") != "" {
		t.Fatalf("Content-Length %d, ETag %q", resp.ContentLength, resp.Header.Get("ETag"))
	}

	for _, tc := range []struct{ path, hdr, val string }{
		{"/fragment", "HX-Request", "true"},
		{"/gz", "", ""},
	} {
		_, body := get(t, ts.URL+tc.path, tc.hdr, tc.val)
		if strings.Contains(body, ScriptPath) {
			t.Errorf("%s: script injected into %q", tc.path, body)
		}
	}
	if _, body := get(t, ts.URL+"/", "HX-Request", "true", "HX-Request-Type", "full"); !strings.Contains(body, ScriptPath) {
		t.Error("boosted full page did not get the script")
	}

	_, body = get(t, ts.URL+"/api")
	host := strings.TrimPrefix(ts.URL, "http://")
	if body != `{"host":"`+host+`","xff":"`+host+`"}` {
		t.Fatalf("api saw %s, want host %s", body, host)
	}

	// Switch to a new instance.
	p.SetBackend(unixServer(t, app("v2")))
	if _, body := get(t, ts.URL+"/"); !strings.Contains(body, "<h1>v2</h1>") {
		t.Fatalf("after switch: %q", body)
	}
}

func TestScript(t *testing.T) {
	_, ts := newProxy(t)
	resp, body := get(t, ts.URL+ScriptPath)
	if resp.Header.Get("Content-Type") != "text/javascript; charset=utf-8" || !strings.Contains(body, "EventSource") {
		t.Fatalf("script: %v %q", resp.Header, body)
	}
}

func TestProblemPage(t *testing.T) {
	p, ts := newProxy(t)
	p.SetBackend(unixServer(t, app("old")))

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {\n\tx := 1\n}\n"), 0o644)
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	p.SetProblem(FromBuildError(&devbuild.Error{
		Step:   "go build",
		Output: "./main.go:4:2: declared and not used: x <script>",
		Diags:  []devbuild.Diagnostic{{File: "main.go", Line: 4, Col: 2, Msg: "declared and not used: x <script>"}},
	}), root)

	resp, body := get(t, ts.URL+"/", "Sec-Fetch-Dest", "document")
	if resp.StatusCode != 500 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	for _, s := range []string{"Build failed", "main.go:4:2", "x := 1", `class="row err"`, "&lt;script&gt;", ScriptPath} {
		if !strings.Contains(body, s) {
			t.Errorf("problem page lacks %q", s)
		}
	}
	if strings.Contains(body, "x <script>") {
		t.Error("diagnostic not escaped")
	}

	// Assets and API calls still reach the previous instance.
	if _, body := get(t, ts.URL+"/api", "Sec-Fetch-Dest", "empty"); !strings.HasPrefix(body, `{"host"`) {
		t.Fatalf("api during problem: %q", body)
	}
	// htmx is told to reload the whole page.
	if resp, _ := get(t, ts.URL+"/", "HX-Request", "true"); resp.Header.Get("HX-Refresh") != "true" {
		t.Fatal("htmx request did not get HX-Refresh")
	}

	p.SetProblem(nil, nil)
	if _, body := get(t, ts.URL+"/", "Sec-Fetch-Dest", "document"); !strings.Contains(body, "<h1>old</h1>") {
		t.Fatalf("after clearing: %q", body)
	}
}

func TestUnreachable(t *testing.T) {
	p, ts := newProxy(t)
	p.SetBackend(filepath.Join(t.TempDir(), "gone.sock"))
	if resp, body := get(t, ts.URL+"/", "Accept", "text/html"); resp.StatusCode != 502 || !strings.Contains(body, "Application unreachable") {
		t.Fatalf("navigation: %d %q", resp.StatusCode, body)
	}
	if resp, _ := get(t, ts.URL+"/api"); resp.StatusCode != 502 {
		t.Fatalf("api: %d", resp.StatusCode)
	}
}

func TestEvents(t *testing.T) {
	p, ts := newProxy(t)
	p.Reload() // generation 1 before the browser connects

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", ts.URL+EventsPath, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("Content-Type %q", resp.Header.Get("Content-Type"))
	}
	rd := bufio.NewReader(resp.Body)
	readEvent := func() string {
		var lines []string
		for {
			line, err := rd.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			line = strings.TrimSuffix(line, "\n")
			if line == "" {
				return strings.Join(lines, "|")
			}
			lines = append(lines, line)
		}
	}
	if ev := readEvent(); ev != "retry: 300|event: hello|data: 1" {
		t.Fatalf("hello = %q", ev)
	}
	p.ReloadCSS()
	if ev := readEvent(); ev != "event: css|data: 2" {
		t.Fatalf("css = %q", ev)
	}
	p.Reload()
	if ev := readEvent(); ev != "event: reload|data: 3" {
		t.Fatalf("reload = %q", ev)
	}
	cancel()
	// The client is removed once its request ends.
	deadline := time.Now().Add(2 * time.Second)
	for {
		p.mu.Lock()
		n := len(p.clients)
		p.mu.Unlock()
		if n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("client not removed")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLastIndexFold(t *testing.T) {
	for s, want := range map[string]int{"a</body>b</BODY>": 9, "</Body>": 0, "none": -1, "": -1} {
		if got := lastIndexFold([]byte(s), []byte("</body>")); got != want {
			t.Errorf("lastIndexFold(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestLargePagePassesThrough(t *testing.T) {
	big := strings.Repeat("x", maxInject) + "</body>"
	p, ts := newProxy(t)
	p.SetBackend(unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.(http.Flusher).Flush() // no Content-Length: the size is found while reading
		io.WriteString(w, big)
	})))
	if _, body := get(t, ts.URL+"/"); body != big {
		t.Fatalf("large page changed: %d bytes, want %d", len(body), len(big))
	}
}

func TestUIRouting(t *testing.T) {
	p, ts := newProxy(t)
	p.SetBackend(unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "app") })))
	if resp, _ := get(t, ts.URL+"/_tenon/routes"); resp.StatusCode != 404 {
		t.Errorf("without UI: %d, want 404", resp.StatusCode)
	}
	p.SetUI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "ui "+r.URL.Path)
	}))
	for path, want := range map[string]string{
		"/_tenon/routes": "ui /_tenon/routes",
		"/_tenon/":       "ui /_tenon/",
		"/_tenon":        "ui /_tenon",
	} {
		if _, body := get(t, ts.URL+path); body != want {
			t.Errorf("%s = %q, want %q", path, body, want)
		}
	}
	if resp, body := get(t, ts.URL+ScriptPath); resp.StatusCode != 200 || strings.HasPrefix(body, "ui ") {
		t.Errorf("reload.js = %d %q", resp.StatusCode, body)
	}
	if _, body := get(t, ts.URL+"/_tenonx"); strings.HasPrefix(body, "ui ") {
		t.Errorf("/_tenonx reached the UI")
	}
}

// The application answers uncompressed, so that HTML gets the script.
func TestNoAcceptEncoding(t *testing.T) {
	p, ts := newProxy(t)
	seen := make(chan string, 1)
	p.SetBackend(unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("Accept-Encoding")
	})))
	req, _ := http.NewRequest("GET", ts.URL+"/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if ae := <-seen; ae != "" {
		t.Errorf("backend got Accept-Encoding %q", ae)
	}
}
