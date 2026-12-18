package devrun

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/devproxy"
	"github.com/smxgit/tenon/internal/devui"
)

const mainTmpl = `package main

import (
	"context"
	"io"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() { tenon.Run(wire) }

func wire(a *tenon.App) error {
	a.Group("/", web.Public(), web.Layout(layout)).GET("/", home)
	a.Group("/api", web.Public()).GET("/version", func(context.Context, web.NoInput) (string, error) { return "VERSION", nil })
	return nil
}

func home(context.Context, web.NoInput) (web.View, error) {
	return web.ViewFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, "<h1>VERSION</h1>")
		return err
	}), nil
}

func layout(v web.View) web.View {
	return web.ViewFunc(func(ctx context.Context, w io.Writer) error {
		io.WriteString(w, "<!doctype html><html><body>")
		if err := v.Render(ctx, w); err != nil {
			return err
		}
		_, err := io.WriteString(w, "</body></html>")
		return err
	})
}
`

// newProject writes a Tenon application that uses this repository.
func newProject(t *testing.T) string {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	mod := "module example.com/devapp\n\ngo 1.27\n\nrequire github.com/smxgit/tenon v0.0.0\n\nreplace github.com/smxgit/tenon => " + repo + "\n"
	writeFile(t, dir, "go.mod", mod)
	writeFile(t, dir, "main.go", strings.ReplaceAll(mainTmpl, "VERSION", "v1"))
	return dir
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

type client struct {
	t    *testing.T
	base string
}

func (c client) get(path string, hdr ...string) (int, string) {
	c.t.Helper()
	req, _ := http.NewRequest("GET", c.base+path, nil)
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "Host" {
			req.Host = hdr[i+1]
		}
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// eventually polls until the page contains want.
func (c client) eventually(want string, hdr ...string) (int, string) {
	c.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		code, body := c.get("/", hdr...)
		if strings.Contains(body, want) {
			return code, body
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("page never contained %q; last %d %q", want, code, body)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestRun(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a real application")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	dir := newProject(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	addr := make(chan net.Addr, 1)
	var mu sync.Mutex
	var switches []time.Duration
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{
			Dir:      dir,
			Addr:     "127.0.0.1:0",
			Output:   io.Discard,
			Log:      slog.New(slog.DiscardHandler),
			OnListen: func(a net.Addr) { addr <- a },
			OnSwitch: func(d time.Duration) {
				mu.Lock()
				switches = append(switches, d)
				mu.Unlock()
			},
		})
	}()
	c := client{t: t, base: "http://" + (<-addr).String()}
	nav := []string{"Sec-Fetch-Dest", "document"}

	// First build: the page is served with the reload script.
	_, body := c.eventually("<h1>v1</h1>", nav...)
	if !strings.Contains(body, `<script src="/_tenon/reload.js"></script></body>`) {
		t.Fatalf("reload script missing: %q", body)
	}

	// An edit goes live.
	writeFile(t, dir, "main.go", strings.ReplaceAll(mainTmpl, "VERSION", "v2"))
	c.eventually("<h1>v2</h1>", nav...)

	// A compile error shows the problem page; the API keeps answering from
	// the previous instance.
	writeFile(t, dir, "main.go", strings.ReplaceAll(mainTmpl, "VERSION", "v3")+"\nfunc broken() { x := 1 }\n")
	code, body := c.eventually("Build failed", nav...)
	if code != 500 || !strings.Contains(body, "main.go:") || !strings.Contains(body, "declared and not used") {
		t.Fatalf("problem page: %d %q", code, body)
	}
	if code, body := c.get("/api/version"); code != 200 || body != `"v2"`+"\n" {
		t.Fatalf("api during build error: %d %q", code, body)
	}

	// The fix brings the application back.
	writeFile(t, dir, "main.go", strings.ReplaceAll(mainTmpl, "VERSION", "v4"))
	c.eventually("<h1>v4</h1>", nav...)

	// A configuration the application rejects: the problem page shows its output.
	writeFile(t, dir, "application.yaml", "unknown-key: 1\n")
	code, body = c.eventually("Application failed to start", nav...)
	if code != 500 || !strings.Contains(body, "unknown-key") {
		t.Fatalf("start failure: %d %q", code, body)
	}
	os.Remove(filepath.Join(dir, "application.yaml"))
	c.eventually("<h1>v4</h1>", nav...)

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	mu.Lock()
	defer mu.Unlock()
	t.Logf("switch times: %v", switches)
	if len(switches) < 4 {
		t.Fatalf("switches = %v", switches)
	}
}

func TestNotAModule(t *testing.T) {
	err := Run(context.Background(), Options{Dir: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "no go.mod") {
		t.Fatalf("Run = %v", err)
	}
}

func TestTailBuffer(t *testing.T) {
	tb := &tailBuffer{max: 5}
	io.WriteString(tb, "abc")
	io.WriteString(tb, "defg")
	if tb.String() != "cdefg" {
		t.Fatalf("tail = %q", tb.String())
	}
}

func TestTailwindOutput(t *testing.T) {
	for want, args := range map[string][]string{
		"static/app.css": {"tailwindcss", "-i", "in.css", "-o", "static/app.css"},
		"a.css":          {"tailwindcss", "--output", "a.css"},
		"b.css":          {"tailwindcss", "--output=b.css"},
		"c.css":          {"tailwindcss", "-oc.css"},
		"":               {"tailwindcss", "-i", "in.css"},
	} {
		if got := tailwindOutput(args); got != want {
			t.Errorf("tailwindOutput(%v) = %q, want %q", args, got, want)
		}
	}
	// A stand-in executable, so the test needs no Tailwind.
	bin := filepath.Join(t.TempDir(), "tailwindcss")
	writeFile(t, filepath.Dir(bin), "tailwindcss", "#!/bin/sh\n")
	os.Chmod(bin, 0o755)
	if _, err := newRunner(Options{Dir: newProject(t), Tailwind: []string{bin, "-i", "x.css"}}); err == nil ||
		!strings.Contains(err.Error(), "-o or --output") {
		t.Fatalf("missing output: %v", err)
	}
	r, err := newRunner(Options{Dir: newProject(t), Tailwind: []string{bin, "-o", "./static/app.css"}})
	if err != nil {
		t.Fatal(err)
	}
	defer r.cleanup()
	os.Chmod(bin, 0o644)
	if _, err := newRunner(Options{Dir: newProject(t), Tailwind: []string{bin, "-o", "a.css"}}); err == nil ||
		!strings.Contains(err.Error(), "Tailwind command") {
		t.Fatalf("non-executable Tailwind: %v", err)
	}
	if _, err := newRunner(Options{Dir: newProject(t), Tailwind: []string{"tenon-no-such-tailwind", "-o", "a.css"}}); err == nil {
		t.Fatal("missing Tailwind: no error")
	}
	if !r.ignore("static/app.css", false) || r.ignore("static/other.css", false) {
		t.Fatalf("generated = %q", r.generated)
	}
}

// TestDataDirIgnored checks that files the application writes under data/
// at the project root, such as those of the files module, do not rebuild it.
func TestDataDirIgnored(t *testing.T) {
	r := &runner{}
	if !r.ignore("data/files", true) {
		t.Error("data/files/ at the root is watched")
	}
	// data/ may be a Go package of the application.
	for _, c := range []struct {
		rel   string
		isDir bool
	}{{"data", true}, {"web/data/files", true}, {"data.go", false}, {"data/files", false}, {"database", true}} {
		if r.ignore(c.rel, c.isDir) {
			t.Errorf("ignore(%q, %v) = true", c.rel, c.isDir)
		}
	}
}

// eventuallyAt polls path until it contains want.
func (c client) eventuallyAt(path, want string, hdr ...string) (int, string) {
	c.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		code, body := c.get(path, hdr...)
		if strings.Contains(body, want) {
			return code, body
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("%s never contained %q; last %d %q", path, want, code, body)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestDevUI(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a real application")
	}
	dir := newProject(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr := make(chan net.Addr, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Options{Dir: dir, Addr: "127.0.0.1:0", Output: io.Discard,
			Log: slog.New(slog.DiscardHandler), OnListen: func(a net.Addr) { addr <- a }})
	}()
	c := client{t: t, base: "http://" + (<-addr).String()}

	c.eventuallyAt("/_tenon/", "Build ok")
	if code, body := c.eventuallyAt("/_tenon/routes", "/api/version"); code != 200 {
		t.Fatalf("routes: %d %q", code, body)
	}
	if code, _ := c.get("/_tenon/config"); code != 200 {
		t.Fatalf("config: %d", code)
	}
	if code, _ := c.get("/_tenon/routes", "Host", "evil.example"); code != 403 {
		t.Errorf("foreign host: %d, want 403", code)
	}

	// A compile error: the pages still answer, with the last data.
	writeFile(t, dir, "main.go", strings.ReplaceAll(mainTmpl, "VERSION", "v2")+"\nfunc broken() { x := 1 }\n")
	code, body := c.eventuallyAt("/_tenon/routes", "Build failed")
	if code != 200 || !strings.Contains(body, "/api/version") {
		t.Fatalf("routes during build error: %d %q", code, body)
	}
	writeFile(t, dir, "main.go", strings.ReplaceAll(mainTmpl, "VERSION", "v3"))
	c.eventuallyAt("/_tenon/", "Build ok")

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Run = %v", err)
	}
}

func TestExitedShowsInUI(t *testing.T) {
	r := &runner{log: slog.New(slog.DiscardHandler), proxy: devproxy.New(slog.New(slog.DiscardHandler))}
	r.ui = devui.New(devui.Options{Name: "n", Addr: "localhost:8080", App: devui.SocketApp(func() string { return "" })})
	in := &instance{tail: &tailBuffer{}}
	r.current = in
	r.setBuild(devui.BuildState{OK: true})
	r.exited(in)
	req := httptest.NewRequest("GET", "http://localhost:8080/_tenon/", nil)
	req.RemoteAddr = "127.0.0.1:1"
	w := httptest.NewRecorder()
	r.ui.ServeHTTP(w, req)
	if !strings.Contains(w.Body.String(), "Application exited") {
		t.Errorf("top bar does not say the application exited")
	}
}

const appTest = `package main

import "testing"

func TestLayout(t *testing.T) {
	if layout(nil) == nil {
		t.Fatal("no layout")
	}
}
`

func startDev(t *testing.T, o Options) client {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	addr := make(chan net.Addr, 1)
	done := make(chan error, 1)
	o.Addr, o.Output, o.Log = "127.0.0.1:0", io.Discard, slog.New(slog.DiscardHandler)
	o.OnListen = func(a net.Addr) { addr <- a }
	go func() { done <- Run(ctx, o) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run = %v", err)
		}
	})
	return client{t: t, base: "http://" + (<-addr).String()}
}

func TestContinuousTests(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a real application")
	}
	dir := newProject(t)
	writeFile(t, dir, "main_test.go", appTest)
	c := startDev(t, Options{Dir: dir, Tests: true})
	_, body := c.eventuallyAt("/_tenon/tests", "1 passed")
	if !strings.Contains(body, "%") {
		t.Errorf("no coverage on the tests page:\n%s", body)
	}
	writeFile(t, dir, "broken_test.go", "package main\n\nimport \"testing\"\n\nfunc TestBroken(t *testing.T) { t.Fatal(\"broken on purpose\") }\n")
	_, body = c.eventuallyAt("/_tenon/tests", "TestBroken")
	if !strings.Contains(body, "broken on purpose") {
		t.Errorf("failure output missing:\n%s", body)
	}
	c.eventuallyAt("/_tenon/", "Tests: 1 failed")
}

func TestNoTestsOption(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a real application")
	}
	dir := newProject(t)
	writeFile(t, dir, "main_test.go", appTest)
	c := startDev(t, Options{Dir: dir})
	c.eventuallyAt("/_tenon/", "Build ok")
	time.Sleep(3 * time.Second)
	if _, body := c.get("/_tenon/tests"); !strings.Contains(body, "Continuous tests are off") {
		t.Errorf("tests page:\n%s", body)
	}
}

func TestInstanceEnvDropsEditor(t *testing.T) {
	t.Setenv("TENON_EDITOR", "idea://open?file={file}")
	r := &runner{}
	for _, kv := range r.env(&instance{appSock: "a", mgmtSock: "m"}) {
		if strings.HasPrefix(kv, "TENON_EDITOR=") {
			t.Error("the application gets TENON_EDITOR")
		}
	}
}

const mailMain = `package main

import (
	"context"
	"embed"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/mail"
	"github.com/smxgit/tenon/web"
)

//go:embed mail
var mailFiles embed.FS

func main() { tenon.Run(wire) }

func wire(a *tenon.App) error {
	a.Install(mail.Module(mailFiles))
	m := a.Need[*mail.Mailer]()
	a.Group("/", web.Public()).GET("/send", func(ctx context.Context, _ web.NoInput) (string, error) {
		return "sent", m.Send(ctx, mail.Message{To: []string{"zoe@example.com"}, Template: "welcome", Data: map[string]any{"Name": "Zoë"}})
	})
	a.Group("/api", web.Public()).GET("/version", func(context.Context, web.NoInput) (string, error) { return "VERSION", nil })
	return nil
}
`

func TestMailCapturedLive(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a real application")
	}
	dir := newProject(t)
	writeFile(t, dir, "main.go", strings.ReplaceAll(mailMain, "VERSION", "v1"))
	os.MkdirAll(filepath.Join(dir, "mail"), 0o755)
	writeFile(t, dir, "mail/welcome.html", `{{define "subject"}}Welcome, {{.Name}}{{end}}{{define "content"}}{{template "paragraph" args "Text" "Hi"}}{{end}}`)
	writeFile(t, dir, "mail/welcome.sample.json", `{"Name": "Zoë"}`)
	writeFile(t, dir, "application.yaml", "mail:\n  from: Shop <shop@example.com>\n")
	c := startDev(t, Options{Dir: dir})
	c.eventuallyAt("/api/version", "v1")
	if code, body := c.get("/send"); code != 200 {
		t.Fatalf("send = %d %s", code, body)
	}
	c.eventuallyAt("/_tenon/mail", "Welcome, Zoë")
	writeFile(t, dir, "main.go", strings.ReplaceAll(mailMain, "VERSION", "v2"))
	c.eventuallyAt("/api/version", "v2")
	if _, body := c.get("/_tenon/mail"); !strings.Contains(body, "Welcome, Zoë") {
		t.Error("the inbox did not survive the restart")
	}
	if code, body := c.get("/_tenon/mail/preview/welcome"); !strings.Contains(body, "Welcome") {
		t.Errorf("preview = %d:\n%s", code, body)
	}
}
