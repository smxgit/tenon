package web

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// OpenAPIInfo is the info object of an OpenAPI document.
type OpenAPIInfo struct {
	Title       string
	Version     string
	Description string
}

// problemSchema is the schema of RFC 9457 error responses.
const problemSchema = `{"type":"object","properties":{` +
	`"type":{"type":"string"},"title":{"type":"string"},"status":{"type":"integer"},` +
	`"detail":{"type":"string"},"code":{"type":"string"},"request_id":{"type":"string"},` +
	`"errors":{"type":"array","items":{"type":"object","properties":{"field":{"type":"string"},"message":{"type":"string"}},"required":["field","message"]}}},` +
	`"required":["type","title","status"]}`

const problemName = "Problem"

// OpenAPI returns the OpenAPI 3.1 document of the typed JSON routes: their
// parameters and bodies as tenon generate described them, their response,
// and errors as application/problem+json. HTML pages and plain handlers
// are left out. It is built once, at startup, and is deterministic.
func (r *Router) OpenAPI(info OpenAPIInfo) ([]byte, error) {
	components := map[string]string{problemName: problemSchema}
	var errs []error
	use := func(s *Schema) jsontext.Value {
		if s == nil {
			return jsontext.Value(`{}`)
		}
		for _, name := range refs(s.JSON, s.Components, map[string]bool{}) {
			c := s.Components[name]
			if prev, ok := components[name]; ok && prev != c {
				errs = append(errs, fmt.Errorf("web: two types have the schema name %q", name))
				continue
			}
			components[name] = c
		}
		return jsontext.Value(s.JSON)
	}
	problem := map[string]any{"application/problem+json": map[string]any{
		"schema": map[string]string{"$ref": "#/components/schemas/" + problemName}}}
	paths := map[string]map[string]any{}
	for _, rt := range r.Routes() {
		if rt.doc == nil {
			continue
		}
		op := map[string]any{}
		var params []any
		declared := map[string]bool{}
		if in := rt.doc.in; in != nil {
			for _, p := range in.Params {
				params = append(params, map[string]any{"name": p.Name, "in": p.In,
					"required": p.Required || p.In == "path", "schema": jsontext.Value(p.Schema)})
				if p.In == "path" {
					declared[p.Name] = true
				}
			}
			if in.Body != nil {
				op["requestBody"] = map[string]any{"required": in.BodyRequired, "content": map[string]any{
					in.BodyType: map[string]any{"schema": use(in.Body)}}}
			}
		}
		path, names := openAPIPath(rt.Pattern)
		for _, n := range names {
			if !declared[n] {
				params = append(params, map[string]any{"name": n, "in": "path", "required": true,
					"schema": map[string]string{"type": "string"}})
			}
		}
		if params != nil {
			op["parameters"] = params
		}
		ok := map[string]any{"description": http.StatusText(rt.doc.status)}
		if rt.doc.status != http.StatusNoContent {
			ok["content"] = map[string]any{"application/json": map[string]any{"schema": use(rt.doc.out)}}
		}
		responses := map[string]any{
			fmt.Sprint(rt.doc.status): ok,
			"default":                 map[string]any{"description": "Error", "content": problem},
		}
		if rt.Access != "public" {
			op["x-tenon-access"] = rt.Access
			responses["401"] = map[string]any{"description": "Not logged in", "content": problem}
			responses["403"] = map[string]any{"description": "Forbidden", "content": problem}
		}
		op["responses"] = responses
		if paths[path] == nil {
			paths[path] = map[string]any{}
		}
		paths[path][strings.ToLower(rt.Method)] = op
	}
	if len(errs) > 0 {
		return nil, errs[0]
	}
	schemas := map[string]jsontext.Value{}
	for name, c := range components {
		schemas[name] = jsontext.Value(c)
	}
	inf := map[string]string{"title": info.Title, "version": info.Version}
	if info.Description != "" {
		inf["description"] = info.Description
	}
	doc := map[string]any{
		"openapi":    "3.1.1",
		"info":       inf,
		"paths":      paths,
		"components": map[string]any{"schemas": schemas},
	}
	b, err := json.Marshal(doc, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("web: openapi: %w", err)
	}
	return b, nil
}

var refPattern = regexp.MustCompile(`"#/components/schemas/([^"]+)"`)

// refs lists the components that schema refers to, transitively, sorted.
func refs(schema string, comps map[string]string, seen map[string]bool) []string {
	for _, m := range refPattern.FindAllStringSubmatch(schema, -1) {
		if name := m[1]; !seen[name] {
			if _, ok := comps[name]; !ok {
				continue
			}
			seen[name] = true
			refs(comps[name], comps, seen)
		}
	}
	return slices.Sorted(maps.Keys(seen))
}

// openAPIPath turns a ServeMux pattern into an OpenAPI path and lists its
// parameters: {name...} becomes {name}, {$} is dropped.
func openAPIPath(pattern string) (string, []string) {
	pattern = strings.TrimSuffix(pattern, "{$}")
	var names []string
	var b strings.Builder
	for {
		i := strings.IndexByte(pattern, '{')
		if i < 0 {
			b.WriteString(pattern)
			break
		}
		j := strings.IndexByte(pattern[i:], '}')
		if j < 0 {
			b.WriteString(pattern)
			break
		}
		name := strings.TrimSuffix(pattern[i+1:i+j], "...")
		names = append(names, name)
		b.WriteString(pattern[:i] + "{" + name + "}")
		pattern = pattern[i+j+1:]
	}
	return b.String(), names
}
