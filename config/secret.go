package config

import (
	"fmt"
	"log/slog"
)

// mask replaces secret values wherever they would be printed.
const mask = "******"

// Secret holds a configuration value that must never be printed. fmt, slog,
// JSON and text marshaling all render it as "******"; call [Secret.Value]
// to read it. Keys bound to a Secret are also masked by [Config.Entries]
// and in binding errors.
type Secret[T any] struct {
	v T
}

// NewSecret wraps v. It is useful in tests and for values built in code.
func NewSecret[T any](v T) Secret[T] { return Secret[T]{v: v} }

// Value returns the secret value.
func (s Secret[T]) Value() T { return s.v }

// String returns "******".
func (s Secret[T]) String() string { return mask }

// GoString returns "******", for the %#v verb.
func (s Secret[T]) GoString() string { return mask }

// Format writes "******" whatever the verb and flags.
func (s Secret[T]) Format(f fmt.State, verb rune) { _, _ = f.Write([]byte(mask)) }

// LogValue returns "******", so that slog never logs the value.
func (s Secret[T]) LogValue() slog.Value { return slog.StringValue(mask) }

// MarshalJSON returns "******" as a JSON string.
func (s Secret[T]) MarshalJSON() ([]byte, error) { return []byte(`"` + mask + `"`), nil }

// MarshalText returns "******".
func (s Secret[T]) MarshalText() ([]byte, error) { return []byte(mask), nil }

// secretTarget gives the binder access to the wrapped value. The binder
// finds it by type assertion, never by method name.
type secretTarget interface {
	secretTarget() any
}

func (s *Secret[T]) secretTarget() any { return &s.v }
