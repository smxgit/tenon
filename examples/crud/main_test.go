package main

import (
	"context"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
)

// start runs the example with its embedded configuration and the given
// profile, on random ports.
func start(t *testing.T, profile string, extraEnv ...string) (base string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- tenon.RunContext(ctx, wire,
			tenon.WithConfig(config.Options{
				FS:         configFS(),
				Env:        append([]string{"TENON_PROFILE=" + profile}, extraEnv...),
				Args:       []string{"--server.addr=127.0.0.1:0", "--management.addr=127.0.0.1:0"},
				SecretDirs: []string{},
			}),
			tenon.WithLogOutput(io.Discard),
			tenon.OnListen(func(app, _ net.Addr) { addrs <- app.String() }),
		)
	}()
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

func call(t *testing.T, method, u, contentType, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, u, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestAPICrud(t *testing.T) {
	base := start(t, "dev") + "/api/notes"

	resp, body := call(t, "POST", base, "application/json", `{"title":"first","body":"hello"}`)
	if resp.StatusCode != 201 {
		t.Fatalf("create = %d %s", resp.StatusCode, body)
	}
	var n Note
	if err := json.Unmarshal([]byte(body), &n); err != nil || n.Title != "first" {
		t.Fatalf("created %q: %v", body, err)
	}
	id := n.ID.String()

	if resp, body := call(t, "GET", base+"/"+id, "", ""); resp.StatusCode != 200 || !strings.Contains(body, `"first"`) {
		t.Fatalf("get = %d %s", resp.StatusCode, body)
	}
	if resp, body := call(t, "PUT", base+"/"+id, "application/json", `{"title":"renamed","body":""}`); resp.StatusCode != 200 || !strings.Contains(body, "renamed") {
		t.Fatalf("update = %d %s", resp.StatusCode, body)
	}
	if resp, body := call(t, "POST", base, "application/json", `{"title":"  "}`); resp.StatusCode != 422 || !strings.Contains(body, `"field":"title"`) {
		t.Fatalf("invalid = %d %s", resp.StatusCode, body)
	}
	if resp, _ := call(t, "GET", base+"/not-a-uuid", "", ""); resp.StatusCode != 400 {
		t.Fatalf("bad id = %d", resp.StatusCode)
	}
	if resp, _ := call(t, "DELETE", base+"/"+id, "", ""); resp.StatusCode != 204 {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	if resp, body := call(t, "GET", base+"/"+id, "", ""); resp.StatusCode != 404 || resp.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("get deleted = %d %s", resp.StatusCode, body)
	}
}

func TestPages(t *testing.T) {
	base := start(t, "dev")
	form := url.Values{"title": {"<script>x</script>"}, "body": {"b"}}.Encode()

	resp, _ := call(t, "POST", base+"/notes", "application/x-www-form-urlencoded", form)
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/" {
		t.Fatalf("create = %d %v", resp.StatusCode, resp.Header)
	}
	resp, body := call(t, "GET", base+"/", "", "")
	if resp.StatusCode != 200 || !strings.Contains(body, "&lt;script&gt;") || strings.Contains(body, "<script>x") {
		t.Fatalf("list = %d %s", resp.StatusCode, body)
	}
	if !strings.HasPrefix(body, "<!doctype html>") {
		t.Fatalf("full page expected: %s", body)
	}

	resp, body = call(t, "POST", base+"/notes", "application/x-www-form-urlencoded", "title=")
	if resp.StatusCode != 200 || !strings.Contains(body, "Title is required") {
		t.Fatalf("invalid form = %d %s", resp.StatusCode, body)
	}

	req, _ := http.NewRequest("POST", base+"/notes", strings.NewReader("title=evil"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site post = %d, want 403", r.StatusCode)
	}
}

func TestProdProfile(t *testing.T) {
	// The prod configuration must start as is (TLS off behind proxies).
	base := start(t, "prod")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(base + "/api/notes")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/notes = %d", resp.StatusCode)
	}
}
