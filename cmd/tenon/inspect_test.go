package main

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
)

func TestPrintInspect(t *testing.T) {
	var out bytes.Buffer
	routes := `[{"method":"GET","pattern":"/api/x","access":"public","output":"[]main.X"},` +
		`{"method":"GET","pattern":"/","access":"public","output":"web.View","html":true},` +
		`{"method":"POST","pattern":"/api/y","access":"role=admin","input":"main.In","output":"any","reflect_json":true}]`
	if err := printInspect("routes", []byte(routes), false, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"METHOD  PATTERN  ACCESS", "GET     /api/x   public      -        []main.X", "html", "json by reflection"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in\n%s", want, out.String())
		}
	}
	out.Reset()
	if err := printInspect("openapi", []byte(`{"openapi":"3.1.1"}`+"\n"), false, &out); err != nil || out.String() != "{\n  \"openapi\": \"3.1.1\"\n}\n" {
		t.Errorf("openapi = %q, %v", out.String(), err)
	}
	if err := printInspect("config", []byte("listening on :8080"), false, &out); err == nil {
		t.Error("accepted text")
	}
}

// TestInspectExample runs tenon routes on the example application.
func TestInspectExample(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the example")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go not on PATH")
	}
	t.Chdir("../../examples/crud")
	var out, errs bytes.Buffer
	if err := run(context.Background(), []string{"routes", "-profile", "prod"}, &out, &errs); err != nil {
		t.Fatalf("%v\n%s", err, errs.String())
	}
	if !strings.Contains(out.String(), "/api/notes/{id}") || !strings.Contains(out.String(), "main.NoteID") {
		t.Errorf("routes:\n%s", out.String())
	}
}
