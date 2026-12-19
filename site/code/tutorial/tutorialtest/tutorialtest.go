// Package tutorialtest runs a step of the tutorial in a test and makes
// requests to it, as a browser would, without following redirects.
package tutorialtest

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
	"testing"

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
	args := []string{"--server.addr=127.0.0.1:0", "--management.addr=127.0.0.1:0"}
	for _, k := range keys {
		args = append(args, "--"+k)
	}
	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- tenon.RunContext(ctx, wire,
			tenon.Embed(assets),
			tenon.WithConfig(config.Options{
				Env:        env,
				Args:       args,
				SecretDirs: []string{},
			}),
			tenon.WithLogOutput(io.Discard),
			tenon.OnListen(func(app, _ net.Addr) { addrs <- app.String() }),
		)
	}()
	select {
	case a := <-addrs:
		t.Cleanup(func() {
			cancel()
			if err := <-done; err != nil {
				t.Errorf("shutdown: %v", err)
			}
		})
		return "http://" + a
	case err := <-done:
		cancel()
		t.Fatalf("startup: %v", err)
		return ""
	}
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
