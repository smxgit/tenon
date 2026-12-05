package web

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"net/http"
)

// Binder fills a handler input from the request. Bind methods are written
// by hand or generated; they must not use reflection.
type Binder interface {
	Bind(r *http.Request) error
}

// NoInput is the input of handlers that read nothing from the request.
type NoInput struct{}

// Bind does nothing.
func (*NoInput) Bind(*http.Request) error { return nil }

// StatusCoder lets a handler output choose its status code (200 otherwise).
type StatusCoder interface {
	StatusCode() int
}

// NoContent is an output that sends 204 with no body.
type NoContent struct{}

// StatusCode returns 204.
func (NoContent) StatusCode() int { return http.StatusNoContent }

// Created wraps a value sent with status 201.
type Created[T any] struct {
	Value T
}

// StatusCode returns 201.
func (Created[T]) StatusCode() int { return http.StatusCreated }

// MarshalJSONTo encodes the wrapped value with the encoder's options.
func (c Created[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	return json.MarshalEncode(enc, c.Value)
}
