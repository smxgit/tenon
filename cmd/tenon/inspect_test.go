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
	t.Setenv("TENON_DATASOURCE_URL", "sqlite:unused.db") // wiring opens no connection
	var out, errs bytes.Buffer
	if err := run(context.Background(), []string{"routes", "-profile", "prod"}, &out, &errs); err != nil {
		t.Fatalf("%v\n%s", err, errs.String())
	}
	if !strings.Contains(out.String(), "/api/notes/{id}") || !strings.Contains(out.String(), "main.NoteID") {
		t.Errorf("routes:\n%s", out.String())
	}
}

func TestPrintMigrations(t *testing.T) {
	var out bytes.Buffer
	st := `[{"version":1,"name":"create_notes","applied":true,"applied_at":"2026-12-06T10:00:00Z"},{"version":2,"name":"add_users","applied":false}]`
	if err := printMigrations("status", []byte(st), &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "0001     create_notes  2026-12-06T10:00:00Z") || !strings.Contains(out.String(), "add_users     pending") {
		t.Errorf("status:\n%s", out.String())
	}
	out.Reset()
	_ = printMigrations("up", []byte(`[]`), &out)
	_ = printMigrations("down", []byte(`[{"version":2,"name":"add_users"}]`), &out)
	if out.String() != "nothing to do\nreverted 0002_add_users\n" {
		t.Errorf("up/down: %q", out.String())
	}
}

// Inspection runs on a developer's machine: without a profile given or
// set, it uses dev, so that a fresh application's dev settings apply.
func TestInspectProfile(t *testing.T) {
	for _, tt := range []struct{ flag, env, want string }{
		{"", "", "dev"},
		{"", "prod", ""},
		{"prod", "", "prod"},
		{"prod", "staging", "prod"},
	} {
		getenv := func(k string) string {
			if k == "TENON_PROFILE" {
				return tt.env
			}
			return ""
		}
		if got := inspectProfile(tt.flag, getenv); got != tt.want {
			t.Errorf("inspectProfile(%q) with TENON_PROFILE=%q = %q, want %q", tt.flag, tt.env, got, tt.want)
		}
	}
}
