package web

import (
	"context"
	"encoding/json/v2"
	"log/slog"
	"net/http"
	"strings"
	"testing"
)

type apiItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type apiGet struct{ ID int64 }

func (in *apiGet) Bind(r *http.Request) error { return nil }

type apiCreate struct{ Name string }

func (in *apiCreate) Bind(r *http.Request) error { return nil }

func init() {
	comps := map[string]string{
		"apiItem": `{"type":"object","properties":{"id":{"type":"integer"},"name":{"type":"string"},"tags":{"$ref":"#/components/schemas/apiTag"}}}`,
		"apiTag":  `{"type":"string"}`,
		"unused":  `{"type":"string"}`,
	}
	RegisterJSON(JSONCodec[apiItem]{Schema: &Schema{JSON: `{"$ref":"#/components/schemas/apiItem"}`, Components: comps}})
	RegisterInput[apiGet](InputSchema{Params: []Param{{In: "path", Name: "id", Schema: `{"type":"integer"}`},
		{In: "query", Name: "full", Schema: `{"type":"boolean"}`}}})
	RegisterInput[apiCreate](InputSchema{BodyType: "application/json",
		Body: &Schema{JSON: `{"type":"object","properties":{"name":{"type":"string","minLength":1}},"required":["name"]}`}})
}

func TestOpenAPI(t *testing.T) {
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.GET("/api/items/{id}", func(context.Context, apiGet) (apiItem, error) { return apiItem{}, nil }, Require(roleRule("admin")))
	r.POST("/api/items", func(context.Context, apiCreate) (Created[apiItem], error) { return Created[apiItem]{}, nil }, Public())
	r.DELETE("/api/items/{id}", func(context.Context, apiGet) (NoContent, error) { return NoContent{}, nil }, Public())
	r.GET("/files/{path...}", func(context.Context, NoInput) ([]string, error) { return nil, nil }, Public())
	r.GET("/", func(context.Context, NoInput) (View, error) { return nil, nil }, Public())

	b, err := r.OpenAPI(OpenAPIInfo{Title: "Items", Version: "1.0"})
	if err != nil {
		t.Fatal(err)
	}
	again, _ := r.OpenAPI(OpenAPIInfo{Title: "Items", Version: "1.0"})
	if string(again) != string(b) {
		t.Error("not deterministic")
	}
	var doc struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			Parameters []struct {
				Name     string `json:"name"`
				In       string `json:"in"`
				Required bool   `json:"required"`
			} `json:"parameters"`
			RequestBody *struct {
				Required bool `json:"required"`
			} `json:"requestBody"`
			Responses map[string]struct {
				Content map[string]struct {
					Schema map[string]any `json:"schema"`
				} `json:"content"`
			} `json:"responses"`
			Access string `json:"x-tenon-access"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]any `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	if doc.OpenAPI != "3.1.1" || len(doc.Paths) != 3 {
		t.Fatalf("paths: %s", b)
	}
	get := doc.Paths["/api/items/{id}"]["get"]
	if len(get.Parameters) != 2 || !get.Parameters[0].Required || get.Parameters[1].Required || get.Access != "role=admin" {
		t.Errorf("get = %+v", get)
	}
	if _, ok := get.Responses["403"]; !ok || get.Responses["200"].Content["application/json"].Schema["$ref"] != "#/components/schemas/apiItem" {
		t.Errorf("get responses = %+v", get.Responses)
	}
	post := doc.Paths["/api/items"]["post"]
	if post.RequestBody == nil || post.Responses["201"].Content == nil {
		t.Errorf("post = %+v", post)
	}
	if del := doc.Paths["/api/items/{id}"]["delete"]; del.Responses["204"].Content != nil {
		t.Errorf("delete has a body: %+v", del)
	}
	if files := doc.Paths["/files/{path}"]["get"]; len(files.Parameters) != 1 || files.Parameters[0].Name != "path" {
		t.Errorf("files = %+v", files)
	}
	for _, name := range []string{"apiItem", "apiTag", "Problem"} {
		if doc.Components.Schemas[name] == nil {
			t.Errorf("component %s missing", name)
		}
	}
	if doc.Components.Schemas["unused"] != nil || strings.Contains(string(b), `"/"`) {
		t.Errorf("unexpected content: %s", b)
	}
}

func TestOpenAPIPath(t *testing.T) {
	for in, want := range map[string]string{"/a/{id}": "/a/{id}", "/{$}": "/", "/s/{p...}": "/s/{p}", "/x/{a}/y/{b}": "/x/{a}/y/{b}"} {
		if got, _ := openAPIPath(in); got != want {
			t.Errorf("%s = %s, want %s", in, got, want)
		}
	}
}
