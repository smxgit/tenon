package main

import "context"

// NameInput is read from the request as its tags say: ?name=, trimmed,
// "world" when absent, at most 64 characters. tenon generate writes its
// Bind and Validate methods in zz_tenon_gen.go (tenon dev does it on save).
type NameInput struct {
	Name string `query:"name" default:"world" validate:"trim,max=64"`
}

// Greeting is the API response.
type Greeting struct {
	Message string `json:"message"`
}

// hello answers GET /api/hello?name=Ada with {"message":"Hello, Ada!"}.
func hello(_ context.Context, in NameInput) (Greeting, error) {
	return Greeting{Message: "Hello, " + in.Name + "!"}, nil
}
