package sse_test

import (
	"bufio"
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
	"github.com/smxgit/tenon/sse"
	"github.com/smxgit/tenon/web"
)

const serverYAML = "server:\n  addr: 127.0.0.1:0\nmanagement:\n  addr: 127.0.0.1:0\n"

func run(ctx context.Context, yaml string, wire func(a *tenon.App), opts ...tenon.Option) error {
	return tenon.RunContext(ctx, func(a *tenon.App) error {
		a.Install(sse.Module())
		if wire != nil {
			wire(a)
		}
		return nil
	}, append([]tenon.Option{tenon.WithConfig(config.Options{
		FS:  fstest.MapFS{"application.yaml": {Data: []byte(yaml)}},
		Env: []string{"TENON_PROFILE=dev"}, Args: []string{}, SecretDirs: []string{},
	}), tenon.WithLogOutput(io.Discard), tenon.WithInspectOutput(io.Discard)}, opts...)...)
}

func TestModuleConfig(t *testing.T) {
	for key, yaml := range map[string]string{
		"sse.max-age":     "sse:\n  max-age: 0s\n",
		"sse.max-streams": "sse:\n  max-streams: 0\n",
		"sse.keep-alive":  "sse:\n  keep-alive: -1s\n",
	} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if err := run(ctx, serverYAML+yaml, nil); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestModuleProvides(t *testing.T) {
	var hub *sse.Hub
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := run(ctx, serverYAML, func(a *tenon.App) {
		hub, _ = a.Lookup[*sse.Hub]()
		a.Page("/", web.Head(), web.Public())
	}, tenon.WithConfig(config.Options{
		FS:  fstest.MapFS{"application.yaml": {Data: []byte(serverYAML)}},
		Env: []string{"TENON_PROFILE=dev", "TENON_INSPECT=routes"}, Args: []string{}, SecretDirs: []string{},
	}))
	if err != nil || hub == nil {
		t.Fatalf("hub %v, err %v", hub, err)
	}
}

func TestShutdownClosesStreams(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan net.Addr, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, "server:\n  addr: 127.0.0.1:0\n  shutdown:\n    timeout: 10s\nmanagement:\n  addr: 127.0.0.1:0\n", func(a *tenon.App) {
			hub := a.Need[*sse.Hub]()
			a.GET("/events", func(ctx context.Context, _ web.NoInput) (web.View, error) {
				return hub.Subscribe(ctx, "orders")
			}, web.Public())
		}, tenon.OnListen(func(app, _ net.Addr) { addrs <- app }))
	}()
	addr := (<-addrs).String()
	var bodies []io.ReadCloser
	for range 100 {
		var resp *http.Response
		var err error
		for range 50 { // the servers listen before they serve
			if resp, err = http.Get("http://" + addr + "/events"); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("stream: %v %v", resp, err)
		}
		bufio.NewReader(resp.Body).ReadString('\n') // retry:
		bodies = append(bodies, resp.Body)
	}
	start := time.Now()
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("shutdown took %v", d)
	}
	for _, b := range bodies {
		io.Copy(io.Discard, b) // reaches EOF
		b.Close()
	}
}

// early gets the hub before sse.Module is installed, as sse.Relay may.
type early struct{ hub **sse.Hub }

func (e early) Install(a *tenon.App) error {
	h, err := sse.HubOf(a)
	*e.hub = h
	return err
}

func TestModuleOrder(t *testing.T) {
	var first, wired *sse.Hub
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := tenon.RunContext(ctx, func(a *tenon.App) error {
		a.Install(early{&first})
		a.Install(sse.Module())
		wired = a.Need[*sse.Hub]()
		return nil
	}, tenon.WithConfig(config.Options{
		FS:  fstest.MapFS{"application.yaml": {Data: []byte(serverYAML)}},
		Env: []string{"TENON_PROFILE=dev"}, Args: []string{}, SecretDirs: []string{},
	}), tenon.WithLogOutput(io.Discard), tenon.WithInspectOutput(io.Discard))
	if err != nil || first == nil || first != wired {
		t.Fatalf("first %p, wired %p, err %v", first, wired, err)
	}
}

func TestRelayConfig(t *testing.T) {
	for key, yaml := range map[string]string{
		"sse.poll-interval": "sse:\n  poll-interval: 0s\n",
		"sse.retention":     "sse:\n  retention: 30s\n",
	} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := run(ctx, serverYAML+yaml, func(a *tenon.App) { a.Install(sse.Relay(nil)) })
		if err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", key, err)
		}
	}
	// The keys of both modules share the sse section.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run(ctx, serverYAML+"sse:\n  poll-interval: 2s\n  max-age: 1m\n", func(a *tenon.App) {}); err == nil || !strings.Contains(err.Error(), "poll-interval") {
		t.Errorf("poll-interval without the relay: %v", err)
	}
}

func TestRelayNeedsModule(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	err := tenon.RunContext(ctx, func(a *tenon.App) error {
		a.Install(sse.Relay(nil))
		return nil
	}, tenon.WithConfig(config.Options{
		FS:  fstest.MapFS{"application.yaml": {Data: []byte(serverYAML)}},
		Env: []string{"TENON_PROFILE=dev"}, Args: []string{}, SecretDirs: []string{},
	}), tenon.WithLogOutput(io.Discard), tenon.WithInspectOutput(io.Discard))
	if err == nil || !strings.Contains(err.Error(), "sse.Relay needs sse.Module()") {
		t.Errorf("err = %v", err)
	}
}

// Compression, on by default, leaves streams alone.
func TestStreamNotCompressed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addrs := make(chan net.Addr, 1)
	hubs := make(chan *sse.Hub, 1)
	go run(ctx, serverYAML, func(a *tenon.App) {
		hub := a.Need[*sse.Hub]()
		hubs <- hub
		a.GET("/events", func(ctx context.Context, _ web.NoInput) (web.View, error) {
			return hub.Subscribe(ctx, "orders")
		}, web.Public())
	}, tenon.OnListen(func(app, _ net.Addr) { addrs <- app }))
	hub, addr := <-hubs, (<-addrs).String()
	var resp *http.Response
	for range 50 {
		req, _ := http.NewRequest("GET", "http://"+addr+"/events", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		var err error
		if resp, err = http.DefaultTransport.RoundTrip(req); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if resp == nil {
		t.Fatal("no response")
	}
	defer resp.Body.Close()
	if enc := resp.Header.Get("Content-Encoding"); enc != "" {
		t.Fatalf("stream compressed: %q", enc)
	}
	br := bufio.NewReader(resp.Body)
	br.ReadString('\n') // : connected
	br.ReadString('\n')
	time.Sleep(50 * time.Millisecond)
	if err := hub.Publish(ctx, "orders", sse.Signal("changed")); err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 1)
	go func() { l, _ := br.ReadString('\n'); got <- l }()
	select {
	case l := <-got:
		if l != "event: changed\n" {
			t.Errorf("line %q", l)
		}
	case <-time.After(2 * time.Second):
		t.Error("the event did not arrive")
	}
}
