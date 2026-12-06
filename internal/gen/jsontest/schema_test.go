package jsontest

import (
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"regexp"
	"testing"
	"time"
	"uuid"
)

// TestSchemasDescribeOutput checks that what encoding/json/v2 writes for
// random values conforms to the generated schemas, with a validator of the
// keywords tenon generate uses.
func TestSchemasDescribeOutput(t *testing.T) {
	comps := map[string]any{}
	for name, s := range tenonSchemas {
		var v any
		if err := json.Unmarshal([]byte(s), &v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		comps[name] = v
	}
	r := rand.New(rand.NewPCG(3, 4))
	for range 300 {
		for name, v := range map[string]any{"Basics": randBasics(r), "Tree": randTree(r, 2)} {
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			var doc any
			if err := json.Unmarshal(b, &doc); err != nil {
				t.Fatal(err)
			}
			if err := validate(comps[name], doc, comps, "$"); err != nil {
				t.Fatalf("%s: %v\n%s", name, err, b)
			}
		}
	}
	// And the validator refuses what the schema excludes.
	if validate(comps["Inner"], map[string]any{"n": 1.0}, comps, "$") == nil {
		t.Error("missing required member accepted")
	}
	if validate(comps["Basics"], map[string]any{}, comps, "$") == nil {
		t.Error("empty Basics accepted")
	}
}

// validate checks v against schema s (decoded JSON) for the keywords that
// generated schemas use.
func validate(s, v any, comps map[string]any, at string) error {
	m, _ := s.(map[string]any)
	if ref, ok := m["$ref"].(string); ok {
		name := ref[len("#/components/schemas/"):]
		return validate(comps[name], v, comps, at)
	}
	if alts, ok := m["anyOf"].([]any); ok {
		for _, a := range alts {
			if validate(a, v, comps, at) == nil {
				return nil
			}
		}
		return fmt.Errorf("%s: %v matches no alternative", at, v)
	}
	switch typ, _ := m["type"].(string); typ {
	case "":
		return nil // {}: anything
	case "null":
		if v != nil {
			return fmt.Errorf("%s: %v is not null", at, v)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			return fmt.Errorf("%s: %v is not a boolean", at, v)
		}
	case "string":
		str, ok := v.(string)
		if !ok {
			return fmt.Errorf("%s: %v is not a string", at, v)
		}
		switch m["format"] {
		case "uuid":
			if _, err := uuid.Parse(str); err != nil {
				return fmt.Errorf("%s: %q: %v", at, str, err)
			}
		case "date-time":
			if _, err := time.Parse(time.RFC3339Nano, str); err != nil {
				return fmt.Errorf("%s: %q: %v", at, str, err)
			}
		}
	case "integer", "number":
		n, ok := v.(float64)
		if !ok {
			return fmt.Errorf("%s: %v is not a number", at, v)
		}
		if typ == "integer" && n != float64(int64(n)) && n < 1<<63 {
			return fmt.Errorf("%s: %v is not an integer", at, v)
		}
		if lo, ok := m["minimum"].(float64); ok && n < lo {
			return fmt.Errorf("%s: %v < %v", at, n, lo)
		}
		if hi, ok := m["maximum"].(float64); ok && n > hi {
			return fmt.Errorf("%s: %v > %v", at, n, hi)
		}
	case "array":
		a, ok := v.([]any)
		if !ok {
			return fmt.Errorf("%s: %v is not an array", at, v)
		}
		if n, ok := m["minItems"].(float64); ok && float64(len(a)) < n {
			return fmt.Errorf("%s: %d items", at, len(a))
		}
		if n, ok := m["maxItems"].(float64); ok && float64(len(a)) > n {
			return fmt.Errorf("%s: %d items", at, len(a))
		}
		for i, e := range a {
			if err := validate(m["items"], e, comps, fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	case "object":
		o, ok := v.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: %v is not an object", at, v)
		}
		req, _ := m["required"].([]any)
		for _, k := range req {
			if _, ok := o[k.(string)]; !ok {
				return fmt.Errorf("%s: member %q missing", at, k)
			}
		}
		props, _ := m["properties"].(map[string]any)
		for k, e := range o {
			if p, ok := props[k]; ok {
				if err := validate(p, e, comps, at+"."+k); err != nil {
					return err
				}
				continue
			}
			if names, ok := m["propertyNames"].(map[string]any); ok {
				if !regexp.MustCompile(names["pattern"].(string)).MatchString(k) {
					return fmt.Errorf("%s: name %q", at, k)
				}
			}
			if ap, ok := m["additionalProperties"]; ok {
				if err := validate(ap, e, comps, at+"."+k); err != nil {
					return err
				}
			} else if props != nil {
				return fmt.Errorf("%s: unexpected member %q", at, k)
			}
		}
	default:
		return fmt.Errorf("%s: type %q not handled by the test validator", at, typ)
	}
	return nil
}
