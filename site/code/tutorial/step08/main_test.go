package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
)

// #region start
// start runs the application on random ports with the dev profile, and
// a database and files of its own in temporary folders.
func start(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- tenon.RunContext(ctx, wire,
			tenon.Embed(assets),
			tenon.WithConfig(config.Options{
				Env:        []string{"TENON_PROFILE=dev"},
				Args: []string{"--server.addr=127.0.0.1:0", "--management.addr=127.0.0.1:0",
					"--datasource.url=sqlite:" + filepath.Join(t.TempDir(), "test.db"),
					"--files.dir=" + filepath.Join(t.TempDir(), "files")},
				SecretDirs: []string{},
			}),
			tenon.WithLogOutput(io.Discard),
			tenon.OnListen(func(app, _ net.Addr) { addrs <- app.String() }),
		)
	}()
	var base string
	select {
	case a := <-addrs:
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

// #endregion start

func get(t *testing.T, url string, header ...string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// #region home
// The login page is public: it answers with the layout and its stylesheet.
func TestHome(t *testing.T) {
	base := start(t)
	code, body := get(t, base+"/login")
	if code != 200 || !strings.Contains(body, "<html") || !strings.Contains(body, "/_assets/htmx-") {
		t.Fatalf("GET /login = %d %q", code, body)
	}
	// The stylesheet link has a fingerprint and is served.
	css := regexp.MustCompile(`href="(/static/app\.[0-9a-f]{12}\.css)"`).FindStringSubmatch(body)
	if css == nil {
		t.Fatalf("no fingerprinted stylesheet in %q", body)
	}
	if code, _ := get(t, base+css[1]); code != 200 {
		t.Fatalf("GET %s = %d", css[1], code)
	}
}

// #endregion home
