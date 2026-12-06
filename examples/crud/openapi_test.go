package main

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"os"
	"testing"
)

// TestOpenAPI reads the document the management port serves.
func TestOpenAPI(t *testing.T) {
	_, mgmt := startBoth(t, "dev")
	resp, err := http.Get(mgmt + "/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	var doc struct {
		Paths      map[string]map[string]jsonAny `json:"paths"`
		Components struct {
			Schemas map[string]jsonAny `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for path, methods := range map[string][]string{
		"/api/notes":      {"get", "post"},
		"/api/notes/{id}": {"get", "put", "delete"},
	} {
		for _, m := range methods {
			if doc.Paths[path][m] == nil {
				t.Errorf("%s %s missing", m, path)
			}
		}
	}
	if doc.Components.Schemas["Note"] == nil || doc.Components.Schemas["Problem"] == nil {
		t.Errorf("schemas: %v", doc.Components.Schemas)
	}
	if doc.Paths["/"] != nil || doc.Paths["/notes"] != nil {
		t.Error("HTML pages are in the document")
	}
	t.Logf("%d paths, %d bytes", len(doc.Paths), len(b))
	if out := os.Getenv("OPENAPI_OUT"); out != "" {
		_ = os.WriteFile(out, b, 0o644)
	}
}

type jsonAny = map[string]any
