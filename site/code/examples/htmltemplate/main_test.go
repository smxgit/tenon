package main

import (
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
)

func TestTemplatePage(t *testing.T) {
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	r := sitetest.Send(t, "GET", app.URL+"/products", "", "")
	for _, want := range []string{"<title>Corner shop</title>", `<script src="/_assets/htmx-`, "<li>Green tea, 4.50 €</li>", "&lt;b&gt;Espresso&lt;/b&gt;"} {
		if !strings.Contains(r.Body, want) {
			t.Errorf("no %s in:\n%s", want, r.Body)
		}
	}
	if strings.Contains(r.Body, "<b>Espresso") {
		t.Error("not escaped")
	}
	r = sitetest.Send(t, "GET", app.URL+"/products", "", "", "HX-Request", "true")
	if strings.Contains(r.Body, "<title>") || !strings.Contains(r.Body, "<h1>Products</h1>") {
		t.Errorf("fragment:\n%s", r.Body)
	}
}
