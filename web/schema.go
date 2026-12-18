package web

import "sync"

// Schema is the JSON Schema (draft 2020-12) of a type, written by tenon
// generate. It refers to named struct types as
// {"$ref":"#/components/schemas/Name"}, and Components holds their
// schemas: those of the generated file, of which the document keeps the
// ones it refers to.
type Schema struct {
	// JSON is the schema, a JSON object.
	JSON string
	// Components are named schemas by name.
	Components map[string]string
}

// Param is a parameter of a request, read by a generated Bind method.
type Param struct {
	// In is path, query, header or cookie.
	In string
	// Name is the name of the parameter in the request.
	Name string
	// Required reports a required parameter.
	Required bool
	// Schema is the JSON Schema of the value, with its validation rules.
	Schema string
}

// InputSchema describes what a generated Bind method reads from a request,
// for the OpenAPI document.
type InputSchema struct {
	Params []Param
	// Body is the schema of the request body, nil when there is none.
	Body *Schema
	// BodyType is the media type of the body: application/json,
	// application/x-www-form-urlencoded, or multipart/form-data for an
	// input with file fields.
	BodyType string
	// BodyRequired is set when a body field is required.
	BodyRequired bool
}

var inputSchemas sync.Map // typeKey[T] -> *InputSchema

// RegisterInput records what the Bind method of T reads. Generated code
// calls it from an init function; the first registration wins.
func RegisterInput[T any](s InputSchema) {
	inputSchemas.LoadOrStore(typeKey[T]{}, &s)
}

func lookupInput[T any]() *InputSchema {
	s, ok := inputSchemas.Load(typeKey[T]{})
	if !ok {
		return nil
	}
	return s.(*InputSchema)
}

// schemaOf returns the schema of the output Out: that of its codec, or of
// the value Created wraps; nil when unknown.
func schemaOf[Out any]() *Schema {
	var zero Out
	if c, ok := any(zero).(interface{ schema() *Schema }); ok {
		return c.schema()
	}
	if c := lookupJSON[Out](); c != nil {
		return c.Schema
	}
	return nil
}
