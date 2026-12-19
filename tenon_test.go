package tenon

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/web"
)

// syncBuffer is a bytes.Buffer safe for concurrent writes by the logger.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func testConfig(yaml string, env ...string) config.Options {
	return config.Options{
		FS:         fstest.MapFS{"application.yaml": {Data: []byte(yaml)}},
		Env:        append([]string{"TENON_PROFILE=dev"}, env...),
		Args:       []string{},
		SecretDirs: []string{},
	}
}

const baseYAML = `
server:
  addr: 127.0.0.1:0
management:
  addr: 127.0.0.1:0
`

type recorder struct {
	mu    sync.Mutex
	calls []string
}

func (r *recorder) add(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, s)
}

func (r *recorder) list() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return strings.Join(r.calls, ",")
}

type store struct {
	name     string
	rec      *recorder
	healthy  error
	startErr error
}

func (s *store) Start(context.Context) error                               { s.rec.add("start " + s.name); return s.startErr }
func (s *store) Stop(context.Context) error                                { s.rec.add("stop " + s.name); return nil }
func (s *store) CheckHealth(context.Context) error                         { return s.healthy }
func (s *store) Greeting(_ context.Context, _ web.NoInput) (string, error) { return "hello", nil }

type addrs struct {
	app, mgmt chan string
}

func listenHook() (addrs, Option) {
	a := addrs{make(chan string, 1), make(chan string, 1)}
	return a, OnListen(func(app, mgmt net.Addr) {
		a.app <- app.String()
		a.mgmt <- mgmt.String()
	})
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestRunContextLifecycle(t *testing.T) {
	rec := &recorder{}
	db := &store{name: "db", rec: rec}
	cache := &store{name: "cache", rec: rec}
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	addr, hook := listenHook()

	done := make(chan error, 1)
	go func() {
		done <- RunContext(ctx, func(a *App) error {
			a.Add("db", db)
			a.Provide(db)
			a.Add("cache", cache)
			a.Group("/api", web.Public()).GET("/greeting", a.Need[*store]().Greeting)
			return nil
		}, WithConfig(testConfig(baseYAML)), WithLogOutput(logs), hook)
	}()
	appAddr, mgmtAddr := <-addr.app, <-addr.mgmt

	waitReady(t, "http://"+mgmtAddr+"/readyz")
	if code, body := get(t, "http://"+appAddr+"/api/greeting"); code != 200 || body != `"hello"`+"\n" {
		t.Fatalf("greeting = %d %q", code, body)
	}
	db.healthy = errors.New("down")
	if code, _ := get(t, "http://"+mgmtAddr+"/readyz"); code != 503 {
		t.Fatalf("readyz with failing check = %d", code)
	}
	if code, _ := get(t, "http://"+mgmtAddr+"/livez"); code != 200 {
		t.Fatalf("livez = %d", code)
	}

	cancel()
	if err := <-done; err != nil {
		t.Fatalf("RunContext: %v", err)
	}
	if got := rec.list(); got != "start db,start cache,stop cache,stop db" {
		t.Fatalf("calls = %s", got)
	}
	for _, want := range []string{`"msg":"started"`, `"msg":"shutting down"`, `"msg":"stopped"`} {
		if !strings.Contains(logs.String(), want) {
			t.Fatalf("logs missing %s:\n%s", want, logs.String())
		}
	}
	if _, err := http.Get("http://" + appAddr + "/api/greeting"); err == nil {
		t.Fatal("server still accepting after shutdown")
	}
}

func waitReady(t *testing.T, url string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if resp, err := http.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("not ready in time")
}

func TestShutdownDrainsInFlightRequests(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	addr, hook := listenHook()
	done := make(chan error, 1)
	go func() {
		done <- RunContext(ctx, func(a *App) error {
			a.Group("/", web.Public()).GET("/slow", func(context.Context, web.NoInput) (string, error) {
				close(started)
				<-release
				return "done", nil
			})
			return nil
		}, WithConfig(testConfig(baseYAML)), WithLogOutput(io.Discard), hook)
	}()
	appAddr := <-addr.app
	<-addr.mgmt

	body := make(chan string, 1)
	go func() {
		_, b := get(t, "http://"+appAddr+"/slow")
		body <- b
	}()
	<-started
	cancel()
	time.Sleep(50 * time.Millisecond)
	close(release)
	if b := <-body; b != `"done"`+"\n" {
		t.Fatalf("in-flight request got %q", b)
	}
	if err := <-done; err != nil {
		t.Fatalf("RunContext: %v", err)
	}
}

func TestStartupFailures(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		env  []string
		wire func(a *App) error
		want string
	}{
		{"wire error", baseYAML, nil, func(*App) error { return errors.New("boom") }, "wiring: boom"},
		{"missing dependency", baseYAML, nil, func(a *App) error { a.Need[*store](); return nil },
			"wiring: app: no value of type *tenon.store was provided"},
		{"route without access", baseYAML, nil, func(a *App) error {
			a.Group("/api").GET("/x", (&store{}).Greeting)
			return nil
		}, "declares no access rule"},
		{"unknown key", baseYAML + "servr:\n  port: 1\n", nil, func(*App) error { return nil },
			"application.yaml:7:9: unknown key servr.port"},
		{"bad value", baseYAML + "log:\n  level: loud\n", nil, func(*App) error { return nil }, "log.level"},
		{"no TLS mode outside dev", baseYAML, []string{"TENON_PROFILE=prod"}, func(*App) error { return nil },
			"server.tls.mode is required"},
		{"component start failure", baseYAML, nil, func(a *App) error {
			a.Add("db", &store{name: "db", rec: &recorder{}, startErr: errors.New("refused")})
			return nil
		}, `start "db": refused`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := testConfig(tt.yaml)
			if tt.env != nil {
				opts.Env = tt.env
			}
			err := RunContext(context.Background(), tt.wire, WithConfig(opts), WithLogOutput(io.Discard))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
		})
	}
}

func TestPortReleasedAfterStartFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().String()
	ln.Close()
	yaml := "server:\n  addr: " + port + "\nmanagement:\n  addr: 127.0.0.1:0\n"
	fail := func(a *App) error {
		a.Add("db", &store{name: "db", rec: &recorder{}, startErr: errors.New("refused")})
		return nil
	}
	for range 2 {
		err := RunContext(context.Background(), fail, WithConfig(testConfig(yaml)), WithLogOutput(io.Discard))
		if err == nil || !strings.Contains(err.Error(), "refused") {
			t.Fatalf("err = %v, want the start failure (not a busy port)", err)
		}
	}
}

// startApp runs an application with yaml added to baseYAML and returns its
// base URL.
func startApp(t *testing.T, yaml string, wire func(a *App) error) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	addr, hook := listenHook()
	done := make(chan error, 1)
	go func() {
		opts := testConfig(baseYAML+yaml, "TENON_SERVER_TRUSTED_PROXIES_0=127.0.0.0/8")
		done <- RunContext(ctx, wire, WithConfig(opts), WithLogOutput(io.Discard), hook)
	}()
	var base string
	select {
	case a := <-addr.app:
		base = "http://" + a
	case err := <-done:
		t.Fatalf("startup: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return base
}

func TestSecurityOnByDefault(t *testing.T) {
	wire := func(a *App) error {
		a.Access(web.Public())
		a.POST("/api/notes", func(context.Context, web.NoInput) (web.NoContent, error) { return web.NoContent{}, nil })
		return nil
	}
	post := func(base string) int {
		req, _ := http.NewRequest("POST", base+"/api/notes", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	base := startApp(t, "", wire)
	resp, err := http.Get(base + "/api/notes")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "'nonce-") || resp.Header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("headers = %v", resp.Header)
	}
	if code := post(base); code != http.StatusForbidden {
		t.Fatalf("cross-site POST = %d", code)
	}

	base = startApp(t, "security:\n  csp: \"off\"\n  csrf:\n    off: true\n", wire)
	resp, err = http.Get(base + "/api/notes")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Content-Security-Policy") != "" {
		t.Fatal("CSP still sent when off")
	}
	if code := post(base); code != http.StatusNoContent {
		t.Fatalf("cross-site POST with csrf off = %d", code)
	}
}

func TestClientBehindTrustedProxy(t *testing.T) {
	base := startApp(t, "", func(a *App) error {
		a.Access(web.Public())
		a.GET("/ip", func(ctx context.Context, _ web.NoInput) (string, error) {
			return web.ClientIP(ctx).String() + " " + strconv.FormatBool(web.IsHTTPS(ctx)), nil
		})
		return nil
	})
	req, _ := http.NewRequest("GET", base+"/ip", nil)
	req.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.7")
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Host = "app.example" // the public name the proxy forwards; HSTS is never sent for localhost or an IP
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != `"198.51.100.7 true"`+"\n" {
		t.Fatalf("body = %q", body)
	}
	if resp.Header.Get("Strict-Transport-Security") == "" {
		t.Fatal("no HSTS for an https client behind the proxy")
	}
}

func TestSessionsInApp(t *testing.T) {
	base := startApp(t, "", func(a *App) error {
		a.Access(web.Public())
		a.POST("/login", func(ctx context.Context, _ web.NoInput) (string, error) {
			s := security.SessionOf(ctx)
			s.Renew()
			s.Set("user", "ada")
			return "ok", nil
		})
		a.GET("/me", func(ctx context.Context, _ web.NoInput) (string, error) {
			u, _ := security.SessionOf(ctx).Get("user")
			return u, nil
		})
		return nil
	})
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	resp, err := client.Post(base+"/login", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if c := resp.Cookies(); len(c) != 1 || c[0].Name != "session" || !c[0].HttpOnly {
		t.Fatalf("cookies = %v", c)
	}
	resp, err = client.Get(base + "/me")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != `"ada"`+"\n" {
		t.Fatalf("me = %q", body)
	}
}

// TestInspect runs the wiring with TENON_INSPECT: it describes the
// application, starts no component and listens on nothing.
func TestInspect(t *testing.T) {
	for _, tc := range []struct{ what, want string }{
		{"routes", `{"method":"GET","pattern":"/api/hello","access":"public","output":"string"}`},
		{"openapi", `"openapi":"3.1.1"`},
		{"config", `{"key":"server.addr","value":"127.0.0.1:0","origin":"application.yaml:3:9"}`},
	} {
		t.Run(tc.what, func(t *testing.T) {
			rec := &recorder{}
			var out bytes.Buffer
			listened := false
			err := RunContext(t.Context(), func(a *App) error {
				s := &store{name: "db", rec: rec}
				a.Add("db", s)
				a.GET("/api/hello", s.Greeting, web.Public())
				return nil
			}, WithConfig(testConfig(baseYAML, "TENON_INSPECT="+tc.what)), WithLogOutput(io.Discard),
				WithInspectOutput(&out), OnListen(func(net.Addr, net.Addr) { listened = true }))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), tc.want) {
				t.Errorf("output = %s, want %s", out.String(), tc.want)
			}
			if rec.list() != "" || listened {
				t.Errorf("started %q, listened %v", rec.list(), listened)
			}
		})
	}
	err := RunContext(t.Context(), func(*App) error { return nil },
		WithConfig(testConfig(baseYAML, "TENON_INSPECT=nope")), WithLogOutput(io.Discard))
	if err == nil || !strings.Contains(err.Error(), "TENON_INSPECT") {
		t.Errorf("bad mode: %v", err)
	}
}

func TestVersion(t *testing.T) {
	// A test binary has no module version: Version says so.
	if v := Version(); v != "(devel)" {
		t.Errorf("Version() = %q", v)
	}
}

// TestInspectDoctor: TENON_INSPECT=doctor lists the required values that
// are missing instead of failing, and describes the security settings.
func TestInspectDoctor(t *testing.T) {
	type DB struct {
		URL string `cfg:"url" validate:"required"`
	}
	var out bytes.Buffer
	err := RunContext(t.Context(), func(a *App) error {
		config.Bind[DB](a.Config(), "datasource")
		return nil
	}, WithConfig(testConfig(baseYAML+"security:\n  csrf:\n    off: true\n", "TENON_INSPECT=doctor")),
		WithLogOutput(io.Discard), WithInspectOutput(&out))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"profiles":["dev"]`, `"missing":["datasource.url"]`, `"tls_mode":""`, `"csrf_off":true`, `"log_level":"info"`, `"trusted_proxies":0`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output %s lacks %s", out.String(), want)
		}
	}
	// Errors other than a missing value still fail.
	err = RunContext(t.Context(), func(*App) error { return nil },
		WithConfig(testConfig(baseYAML+"log:\n  level: loud\n", "TENON_INSPECT=doctor")),
		WithLogOutput(io.Discard), WithInspectOutput(io.Discard))
	if err == nil || !strings.Contains(err.Error(), "log.level") {
		t.Errorf("bad level: %v", err)
	}
}

func TestDoctorListsUnknownKeys(t *testing.T) {
	var out bytes.Buffer
	err := RunContext(t.Context(), func(*App) error { return nil },
		WithConfig(testConfig(baseYAML+"mail:\n  from: x\n", "TENON_INSPECT=doctor")),
		WithLogOutput(io.Discard), WithInspectOutput(&out))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"unknown":[{"key":"mail.from","origin":"application.yaml:7:9"}]`) {
		t.Errorf("output %s lacks the unknown key", out.String())
	}
}

func TestUnknownKeyStillFailsStartup(t *testing.T) {
	err := RunContext(t.Context(), func(*App) error { return nil },
		WithConfig(testConfig(baseYAML+"mail:\n  from: x\n", "TENON_INSPECT=routes")),
		WithLogOutput(io.Discard), WithInspectOutput(io.Discard))
	if err == nil || !strings.Contains(err.Error(), "unknown key mail.from") {
		t.Errorf("err = %v", err)
	}
}

func TestAppOnShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	addr, hook := listenHook()
	called := make(chan struct{}, 2)
	done := make(chan error, 1)
	go func() {
		done <- RunContext(ctx, func(a *App) error {
			a.OnShutdown(func() { called <- struct{}{} })
			a.Group("/api", web.Public()).GET("/x", func(context.Context, web.NoInput) (string, error) { return "x", nil })
			return nil
		}, WithConfig(testConfig(baseYAML)), WithLogOutput(io.Discard), hook)
	}()
	<-addr.app
	waitReady(t, "http://"+<-addr.mgmt+"/readyz")
	select {
	case <-called:
		t.Fatal("OnShutdown ran before shutdown")
	default:
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case <-called:
	case <-time.After(time.Second):
		t.Fatal("OnShutdown did not run")
	}
	if len(called) != 0 {
		t.Error("OnShutdown ran twice")
	}
}

func TestCompressionWired(t *testing.T) {
	page := strings.Repeat("<p>compressible</p>", 300)
	serve := func(yaml string) (int, string, string) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		addr, hook := listenHook()
		done := make(chan error, 1)
		go func() {
			done <- RunContext(ctx, func(a *App) error {
				a.Page("/", web.ViewFunc(func(_ context.Context, w io.Writer) error { _, err := io.WriteString(w, page); return err }), web.Public())
				return nil
			}, WithConfig(testConfig(yaml)), WithLogOutput(io.Discard), hook)
		}()
		var app, mgmt string
		select {
		case app = <-addr.app:
			mgmt = <-addr.mgmt
		case err := <-done:
			return 0, "", err.Error()
		}
		waitReady(t, "http://"+mgmt+"/readyz")
		enc := func(url string) string {
			req, _ := http.NewRequest("GET", url, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			resp, err := http.DefaultTransport.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			return resp.Header.Get("Content-Encoding")
		}
		e1, e2 := enc("http://"+app+"/"), enc("http://"+mgmt+"/readyz")
		cancel()
		<-done
		return 1, e1, e2
	}
	if _, page, ready := serve(baseYAML); page != "gzip" || ready != "" {
		t.Errorf("default: page %q, readyz %q", page, ready)
	}
	if _, page, _ := serve("server:\n  addr: 127.0.0.1:0\n  compression:\n    enabled: false\nmanagement:\n  addr: 127.0.0.1:0\n"); page != "" {
		t.Errorf("disabled: page %q", page)
	}
	if n, _, msg := serve("server:\n  addr: 127.0.0.1:0\n  compression:\n    min-size: -1\nmanagement:\n  addr: 127.0.0.1:0\n"); n != 0 || !strings.Contains(msg, "server.compression.min-size") {
		t.Errorf("min-size -1: %q", msg)
	}
}

// With the configuration embedded, .env still comes from the working
// directory: it holds a developer's local values and is never committed.
func TestEmbedReadsDotEnvFromWorkingDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("TENON_LOG_LEVEL=debug\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	files := fstest.MapFS{"config/application.yaml": {Data: []byte(baseYAML)}}
	for _, order := range []string{"embed first", "config first"} {
		t.Run(order, func(t *testing.T) {
			opts := []Option{Embed(files), WithConfig(config.Options{
				Env: []string{"TENON_PROFILE=dev", "TENON_INSPECT=config"}, Args: []string{}, SecretDirs: []string{},
			})}
			if order == "config first" {
				opts[0], opts[1] = opts[1], opts[0]
			}
			var out bytes.Buffer
			opts = append(opts, WithLogOutput(io.Discard), WithInspectOutput(&out))
			if err := RunContext(t.Context(), func(*App) error { return nil }, opts...); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), `"key":"log.level","value":"debug"`) {
				t.Errorf("config = %s", out.String())
			}
		})
	}
}
