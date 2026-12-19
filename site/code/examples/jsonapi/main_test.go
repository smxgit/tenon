package main

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
)

const typ = "application/json"

func start(t *testing.T) *sitetest.App {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

func TestReadAndWrite(t *testing.T) {
	base := start(t).URL
	r := sitetest.Send(t, "GET", base+"/api/products/1", "", "")
	if r.Status != 200 || r.Header.Get("Content-Type") != "application/json" ||
		strings.TrimSpace(r.Body) != `{"id":1,"name":"Green tea","price_cents":450,"tags":["tea"]}` {
		t.Errorf("GET = %d %v %s", r.Status, r.Header, r.Body)
	}
	r = sitetest.Send(t, "GET", base+"/api/products/2", "", "")
	if strings.Contains(r.Body, "tags") {
		t.Errorf("omitempty: %s", r.Body)
	}
	r = sitetest.Send(t, "POST", base+"/api/products", typ, `{"name":"Oolong","price_cents":600}`)
	if r.Status != 201 || r.Header.Get("Location") != "/api/products/3" || !strings.Contains(r.Body, `"id":3`) {
		t.Errorf("POST = %d %v %s", r.Status, r.Header, r.Body)
	}
	r = sitetest.Send(t, "PUT", base+"/api/products/3/price", typ, `{"price_cents":650}`)
	if r.Status != 200 || !strings.Contains(r.Body, `"price_cents":650`) {
		t.Errorf("PUT = %d %s", r.Status, r.Body)
	}
	r = sitetest.Send(t, "DELETE", base+"/api/products/3", "", "")
	if r.Status != 204 || r.Body != "" {
		t.Errorf("DELETE = %d %q", r.Status, r.Body)
	}
}

func TestProblems(t *testing.T) {
	base := start(t).URL
	for _, tc := range []struct {
		name, method, path, body string
		code                     int
		want                     string
	}{
		{"not found", "GET", "/api/products/9", "", 404, `"detail":"no such product"`},
		{"invalid field", "POST", "/api/products", `{"name":"","price_cents":-1}`, 422, `"errors":[`},
		{"unknown field", "POST", "/api/products", `{"name":"Tea","colour":"green"}`, 400, `not valid JSON for this endpoint`},
		{"not JSON", "POST", "/api/products", `name=Tea`, 400, `"status":400`},
		{"too large", "POST", "/api/products", `{"name":"` + strings.Repeat("a", 2<<20) + `"}`, 413, `"status":413`},
	} {
		r := sitetest.Send(t, tc.method, base+tc.path, typ, tc.body)
		if r.Status != tc.code || r.Header.Get("Content-Type") != "application/problem+json" || !strings.Contains(r.Body, tc.want) {
			t.Errorf("%s = %d %s %s", tc.name, r.Status, r.Header.Get("Content-Type"), r.Body)
		}
	}
}

func TestOpenAPI(t *testing.T) {
	app := start(t)
	r := sitetest.Send(t, "GET", app.Management+"/openapi.json", "", "")
	for _, want := range []string{`"openapi":"3.1`, `"/api/products/{id}"`, `"Product"`, `"price_cents"`} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("no %s in %d %.300s", want, r.Status, r.Body)
		}
	}
	if code, _ := sitetest.Get(t, app.URL+"/openapi.json"); code == 200 {
		t.Error("the OpenAPI document is on the application port")
	}
}
