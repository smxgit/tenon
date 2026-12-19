package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
	"github.com/smxgit/tenon/web"
)

func start(t *testing.T) *sitetest.App {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

// Errors for the client: their status and message are sent as they are.
func TestClientErrors(t *testing.T) {
	base := start(t).URL
	for _, tc := range []struct {
		method, path, body string
		code               int
		want               []string
	}{
		{"GET", "/api/orders/9", "", 404, []string{`"code":"not_found"`, `"detail":"no such order"`}},
		{"POST", "/api/orders", `{"product":"tea","quantity":9}`, 422, []string{`{"field":"quantity","message":"only 5 left in stock"}`}},
		{"POST", "/api/orders/1/pay", "", 409, []string{`"code":"conflict"`, `"detail":"the order is already paid"`}},
	} {
		r := sitetest.Send(t, tc.method, base+tc.path, "application/json", tc.body)
		if r.Status != tc.code || r.Header.Get("Content-Type") != "application/problem+json" {
			t.Errorf("%s %s = %d %s", tc.method, tc.path, r.Status, r.Body)
		}
		for _, w := range tc.want {
			if !strings.Contains(r.Body, w) {
				t.Errorf("%s %s: no %s in %s", tc.method, tc.path, w, r.Body)
			}
		}
	}
	r := sitetest.Send(t, "GET", base+"/api/search", "", "")
	if r.Status != 429 || r.Header.Get("Retry-After") != "30" {
		t.Errorf("search = %d %v", r.Status, r.Header)
	}
}

// Any other error is a 500 whose body says nothing of the cause; the
// logs say it, with the request id the body gives.
func TestServerErrors(t *testing.T) {
	app := start(t)
	r := sitetest.Send(t, "GET", app.URL+"/api/report", "", "")
	if r.Status != 500 || strings.Contains(r.Body, "db:") || strings.Contains(r.Body, "report") {
		t.Errorf("report = %d %s", r.Status, r.Body)
	}
	t.Log(r.Body)
	id := between(r.Body, `"request_id":"`, `"`)
	logs := app.Logs.String()
	if id == "" || !strings.Contains(logs, id) || !strings.Contains(logs, "monthly report: db: connection reset by peer") {
		t.Errorf("request id %q; logs:\n%s", id, logs)
	}
	r = sitetest.Send(t, "GET", app.URL+"/api/export", "", "")
	if r.Status != 503 || r.Header.Get("Retry-After") != "60" || !strings.Contains(r.Body, "an export is already running") ||
		strings.Contains(r.Body, "db:") {
		t.Errorf("export = %d %v %s", r.Status, r.Header, r.Body)
	}
	if !strings.Contains(app.Logs.String(), "connection reset") {
		t.Errorf("the cause of export is not logged")
	}
	t.Log(app.Logs.String())
}

// Pages get an HTML error page: Tenon's by default, or the group's.
func TestErrorViews(t *testing.T) {
	base := start(t).URL
	r := sitetest.Send(t, "GET", base+"/orders/9", "", "")
	if r.Status != 404 || !strings.Contains(r.Body, "<h1>404: no such order</h1>") || !strings.Contains(r.Body, "Back to the shop") {
		t.Errorf("custom = %d %s", r.Status, r.Body)
	}
	r = sitetest.Send(t, "GET", base+"/plain/orders/9", "", "")
	if r.Status != 404 || r.Header.Get("Content-Type") != "text/html; charset=utf-8" || !strings.Contains(r.Body, "no such order") {
		t.Errorf("default = %d %v %s", r.Status, r.Header, r.Body)
	}
	t.Log(r.Body)
}

// A web.Error is a Go error: errors.As finds it, even wrapped.
func TestErrorsAs(t *testing.T) {
	err := error(web.NotFound("no such order").WithCause(errDatabase))
	var e *web.Error
	if !errors.As(err, &e) || e.Status != 404 || !errors.Is(err, errDatabase) {
		t.Errorf("As %v, Is %v", errors.As(err, &e), errors.Is(err, errDatabase))
	}
}

func between(s, a, b string) string {
	_, rest, ok := strings.Cut(s, a)
	if !ok {
		return ""
	}
	v, _, _ := strings.Cut(rest, b)
	return v
}

// Paying saves the payment: a second payment is a conflict.
func TestPayTwice(t *testing.T) {
	base := start(t).URL
	if r := sitetest.Send(t, "POST", base+"/api/orders/2/pay", "", ""); r.Status != 200 {
		t.Fatalf("first payment = %d %s", r.Status, r.Body)
	}
	if r := sitetest.Send(t, "POST", base+"/api/orders/2/pay", "", ""); r.Status != 409 {
		t.Errorf("second payment = %d %s", r.Status, r.Body)
	}
}
