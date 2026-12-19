// Package sitetest starts the site's applications (tutorial steps and guide
// examples) in tests and sends requests to them, as a browser would,
// without following redirects.
package sitetest

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
)

// Start runs wire with its embedded assets, the dev profile and random
// ports; keys are configuration overrides such as
// "datasource.url=sqlite:/tmp/x.db". It returns the base URL, and stops
// the application when the test ends.
func Start(t testing.TB, wire func(*tenon.App) error, assets fs.FS, keys ...string) string {
	t.Helper()
	return StartEnv(t, wire, assets, []string{"TENON_PROFILE=dev"}, keys...)
}

// StartEnv is Start with env as the environment, such as the variables a
// container gives: TENON_PROFILE=prod, TENON_DATASOURCE_URL=….
func StartEnv(t testing.TB, wire func(*tenon.App) error, assets fs.FS, env []string, keys ...string) string {
	t.Helper()
	app, err := Launch(t, wire, Options{Assets: assets, Env: env, Keys: keys})
	if err != nil {
		t.Fatalf("startup: %v", err)
	}
	return app.URL
}

// Options says how Launch runs an application.
type Options struct {
	// Assets are the embedded files: config/, static/, migrations/….
	Assets fs.FS
	// Env is the environment; nil means TENON_PROFILE=dev.
	Env []string
	// Keys are configuration overrides such as "log.level=debug".
	Keys []string
	// SecretDirs are directories of secret files; none by default.
	SecretDirs []string
}

// App is an application Launch started.
type App struct {
	// URL and Management are the base URLs of the two ports.
	URL, Management string
	// Logs holds what the application logged.
	Logs *Buffer

	cancel  context.CancelFunc
	done    chan error
	stopped bool
}

// Stop shuts the application down and returns what RunContext returned.
func (a *App) Stop() error {
	if a.stopped {
		return nil
	}
	a.stopped = true
	a.cancel()
	return <-a.done
}

// Launch runs wire on random ports. It returns the startup error, if the
// application does not start; otherwise the application stops when the
// test ends, unless the test stops it before.
func Launch(t testing.TB, wire func(*tenon.App) error, o Options) (*App, error) {
	t.Helper()
	env := o.Env
	if env == nil {
		env = []string{"TENON_PROFILE=dev"}
	}
	args := []string{"--server.addr=127.0.0.1:0", "--management.addr=127.0.0.1:0"}
	for _, k := range o.Keys {
		args = append(args, "--"+k)
	}
	ctx, cancel := context.WithCancel(context.Background())
	app := &App{Logs: &Buffer{}, cancel: cancel, done: make(chan error, 1)}
	addrs := make(chan [2]string, 1)
	opts := []tenon.Option{
		tenon.WithConfig(config.Options{Env: env, Args: args, SecretDirs: append([]string{}, o.SecretDirs...)}),
		tenon.WithLogOutput(app.Logs),
		tenon.OnListen(func(a, m net.Addr) { addrs <- [2]string{a.String(), m.String()} }),
	}
	if o.Assets != nil {
		opts = append(opts, tenon.Embed(o.Assets))
	}
	go func() { app.done <- tenon.RunContext(ctx, wire, opts...) }()
	select {
	case a := <-addrs:
		app.URL, app.Management = "http://"+a[0], "http://"+a[1]
	case err := <-app.done:
		cancel()
		return nil, err
	}
	// The sockets listen before the components start; the servers serve
	// once they have. /livez answers then.
	for {
		select {
		case err := <-app.done:
			cancel()
			return nil, err
		case <-time.After(5 * time.Millisecond):
		}
		if resp, err := client.Get(app.Management + "/livez"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
	}
	t.Cleanup(func() {
		if err := app.Stop(); err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return app, nil
}

// Buffer is a bytes.Buffer safe for the application's goroutines.
type Buffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

// Write appends p.
func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

// String returns what was written.
func (b *Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// client does not follow redirects, so tests see them.
var client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Get requests url; header holds name, value pairs.
func Get(t testing.TB, url string, header ...string) (status int, body string) {
	t.Helper()
	status, _, body = do(t, "GET", url, "", nil, header)
	return status, body
}

// Post sends form to url as a browser form does; header holds name,
// value pairs. It returns the status, the Location header and the body.
func Post(t testing.TB, url string, form url.Values, header ...string) (status int, location, body string) {
	t.Helper()
	return do(t, "POST", url, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), header)
}

// Result is a whole response: status, headers and body.
type Result struct {
	Status int
	Header http.Header
	Body   string
}

// Send sends a request with body of content type typ (none when typ is
// empty); header holds name, value pairs.
func Send(t testing.TB, method, url, typ, body string, header ...string) Result {
	t.Helper()
	return sendWith(t, client, method, url, typ, body, header)
}

// Send is [Send] with the browser's cookies.
func (b *Browser) Send(t testing.TB, method, url, typ, body string, header ...string) Result {
	t.Helper()
	return sendWith(t, b.client, method, url, typ, body, header)
}

func sendWith(t testing.TB, c *http.Client, method, url, typ, body string, header []string) Result {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if typ != "" {
		req.Header.Set("Content-Type", typ)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return Result{Status: resp.StatusCode, Header: resp.Header, Body: string(b)}
}

func do(t testing.TB, method, url, typ string, body io.Reader, header []string) (int, string, string) {
	t.Helper()
	return send(t, client, method, url, typ, body, header)
}

func send(t testing.TB, c *http.Client, method, url, typ string, body io.Reader, header []string) (int, string, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatal(err)
	}
	if typ != "" {
		req.Header.Set("Content-Type", typ)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Location"), string(b)
}

// Browser keeps cookies between requests, as a browser does: a session
// stays logged in. It does not follow redirects either.
type Browser struct {
	client *http.Client
}

// NewBrowser returns a browser with no cookies.
func NewBrowser(t testing.TB) *Browser {
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &Browser{client: &http.Client{Jar: jar, CheckRedirect: client.CheckRedirect}}
}

// Get requests url with the browser's cookies.
func (b *Browser) Get(t testing.TB, url string, header ...string) (status int, body string) {
	t.Helper()
	status, _, body = send(t, b.client, "GET", url, "", nil, header)
	return status, body
}

// Post sends form to url with the browser's cookies.
func (b *Browser) Post(t testing.TB, url string, form url.Values, header ...string) (status int, location, body string) {
	t.Helper()
	return send(t, b.client, "POST", url, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), header)
}

// File is a file field of a multipart form.
type File struct {
	Field, Name string
	Content     []byte
}

// PostMultipart sends fields and files to url as a form with
// enctype="multipart/form-data" does, with the browser's cookies.
func (b *Browser) PostMultipart(t testing.TB, url string, fields url.Values, files []File, header ...string) (status int, location, body string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, vs := range fields {
		for _, v := range vs {
			w.WriteField(k, v)
		}
	}
	for _, f := range files {
		part, err := w.CreateFormFile(f.Field, f.Name)
		if err != nil {
			t.Fatal(err)
		}
		part.Write(f.Content)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return send(t, b.client, "POST", url, w.FormDataContentType(), &buf, header)
}

// Response requests url with the browser's cookies and returns the
// response, its body read, for headers.
func (b *Browser) Response(t testing.TB, url string) (*http.Response, []byte) {
	t.Helper()
	resp, err := b.client.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp, body
}

// Stream opens url, an event stream, with the browser's cookies, and
// returns its lines as they come; the stream closes when the test ends.
func (b *Browser) Stream(t testing.TB, url string) <-chan string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := b.client.Do(req)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	if resp.StatusCode != 200 {
		cancel()
		resp.Body.Close()
		t.Fatalf("GET %s = %d", url, resp.StatusCode)
	}
	lines := make(chan string, 64)
	go func() {
		defer close(lines)
		s := bufio.NewScanner(resp.Body)
		for s.Scan() {
			lines <- s.Text()
		}
	}()
	t.Cleanup(func() { cancel(); resp.Body.Close() })
	return lines
}
