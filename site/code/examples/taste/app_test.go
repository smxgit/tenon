package taste

import (
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
)

func TestTastePage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- tenon.RunContext(ctx, Wire,
			tenon.WithConfig(config.Options{
				FS: fstest.MapFS{"application.yaml": {Data: []byte(
					"server:\n  addr: 127.0.0.1:0\nmanagement:\n  addr: 127.0.0.1:0\n")}},
				Env: []string{"TENON_PROFILE=dev"}, Args: []string{}, SecretDirs: []string{},
			}),
			tenon.WithLogOutput(io.Discard),
			tenon.OnListen(func(app, _ net.Addr) { addr <- app.String() }))
	}()
	var url string
	select {
	case a := <-addr:
		url = "http://" + a + "/"
	case err := <-done:
		t.Fatal(err)
	}
	var body string
	for range 50 {
		resp, err := http.Get(url)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == 200 {
				body = string(b)
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(body, "Hello, Ada!") {
		t.Errorf("body %q", body)
	}
	cancel()
	<-done
}
