package main

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/site/code/sitetest"
)

// start runs the application with a supplier the test can take down.
func start(t *testing.T) (*sitetest.App, *Supplier) {
	t.Helper()
	supplier := &Supplier{}
	app, err := sitetest.Launch(t, func(a *tenon.App) error { return wireWith(a, supplier) }, sitetest.Options{Env: []string{"TENON_PROFILE=prod"},
		Keys: []string{"server.tls.mode=off", "server.trusted-proxies=127.0.0.1/32"}})
	if err != nil {
		t.Fatal(err)
	}
	return app, supplier
}

// /livez says the process runs; /readyz, whether it can serve. Both are
// on the management port only.
func TestProbes(t *testing.T) {
	app, supplier := start(t)
	ready := sitetest.Send(t, "GET", app.Management+"/readyz", "", "")
	if ready.Status != 200 || !strings.Contains(ready.Body, `{"name":"supplier","status":"up"}`) {
		t.Errorf("ready = %d %s", ready.Status, ready.Body)
	}
	supplier.down.Store(true)
	live := sitetest.Send(t, "GET", app.Management+"/livez", "", "")
	ready = sitetest.Send(t, "GET", app.Management+"/readyz", "", "")
	if live.Status != 200 || strings.TrimSpace(live.Body) != `{"status":"up"}` {
		t.Errorf("live = %d %s", live.Status, live.Body)
	}
	if ready.Status != 503 || !strings.Contains(ready.Body, `"status":"down","checks":[{"name":"supplier","status":"down"}`) || strings.Contains(ready.Body, "refused") {
		t.Errorf("ready while down = %d %s", ready.Status, ready.Body)
	}
	if r := sitetest.Send(t, "GET", app.URL+"/readyz", "", ""); r.Status != 404 {
		t.Errorf("readyz on the application port = %d", r.Status)
	}
	if !strings.Contains(app.Logs.String(), `"msg":"health check failed","check":"supplier","error":"supplier: connection refused"`) {
		t.Errorf("logs:\n%s", app.Logs)
	}
}

// An error gives the client a generic 500 with the request's ID, and
// the log the error with the same ID.
func TestRequestID(t *testing.T) {
	app, supplier := start(t)
	supplier.down.Store(true)
	r := sitetest.Send(t, "GET", app.URL+"/api/stock", "", "", "X-Request-ID", "req-7f3e")
	if r.Status != 500 || r.Header.Get("X-Request-ID") != "req-7f3e" || !strings.Contains(r.Body, `"detail":"internal error"`) || strings.Contains(r.Body, "refused") {
		t.Errorf("stock = %d %v %s", r.Status, r.Header, r.Body)
	}
	if !strings.Contains(app.Logs.String(), `"level":"ERROR","msg":"request failed","method":"GET","path":"/api/stock","error":"supplier: stock query: connection refused","request_id":"req-7f3e"`) {
		t.Errorf("logs:\n%s", app.Logs)
	}
	// Without one, the server makes an ID.
	if id := sitetest.Send(t, "GET", app.URL+"/api/stock", "", "").Header.Get("X-Request-ID"); id == "" {
		t.Error("no request ID")
	}
}

// The application's wiring has no route that takes the supplier down.
func TestNoDemoRoute(t *testing.T) {
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r := sitetest.Send(t, "POST", app.URL+"/demo/supplier-down", "", ""); r.Status != 404 && r.Status != 405 {
		t.Errorf("demo route in wire: %d", r.Status)
	}
}
