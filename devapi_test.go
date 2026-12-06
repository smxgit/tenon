package tenon

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/smxgit/tenon/web"
)

// startMgmt runs an application whose management server listens on
// mgmtAddr ("unix" for a socket in a temporary directory) and returns a
// client and base URL for it.
func startMgmt(t *testing.T, mgmtAddr string, wire func(a *App) error, extra ...string) (*http.Client, string) {
	t.Helper()
	env := append([]string{"TENON_SERVER_TRUSTED_PROXIES_0=127.0.0.0/8"}, extra...)
	client := http.DefaultClient
	if mgmtAddr == "unix" {
		dir, err := os.MkdirTemp("", "tn")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.RemoveAll(dir) })
		sock := filepath.Join(dir, "m.sock")
		env = append(env, "TENON_MANAGEMENT_ADDR=unix:"+sock)
		client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		}}}
	} else {
		env = append(env, "TENON_MANAGEMENT_ADDR="+mgmtAddr)
	}
	ctx, cancel := context.WithCancel(context.Background())
	addrs, hook := listenHook()
	done := make(chan error, 1)
	go func() {
		done <- RunContext(ctx, wire, WithConfig(testConfig(baseYAML, env...)), WithLogOutput(io.Discard), hook)
	}()
	var base string
	select {
	case <-addrs.app:
		m := <-addrs.mgmt
		base = "http://" + m
		if mgmtAddr == "unix" {
			base = "http://mgmt"
		}
	case err := <-done:
		t.Fatalf("startup: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return client, base
}

func fetch(t *testing.T, c *http.Client, method, url string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, nil)
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func helloWire(a *App) error {
	a.Access(web.Public())
	a.GET("/api/hello", func(context.Context, web.NoInput) (web.NoContent, error) { return web.NoContent{}, nil })
	return nil
}
