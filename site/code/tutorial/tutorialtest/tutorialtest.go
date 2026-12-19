// Package tutorialtest runs a step of the tutorial in a test and makes
// requests to it, as a browser would, without following redirects.
package tutorialtest

import (
	"context"
	"io"
	"io/fs"
	"net"
	"net/http"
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
				Env:        []string{"TENON_PROFILE=dev"},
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
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header.Get("Location"), string(b)
}
