// Package bind holds the helpers that the Bind and Validate methods made by
// tenon generate call. Application code rarely uses it directly: declare an
// input struct with tags and run tenon generate (tenon dev does it on save).
//
//	type NoteInput struct {
//		ID    int64  `path:"id"`
//		Title string `form:"title" validate:"required,max=120"`
//		Page  int    `query:"page" default:"1" validate:"min=1"`
//	}
//
// A web.Upload field tagged file:"name" receives a file of a
// multipart/form-data body; its maxsize and types rules, and max on a
// []web.Upload, are required.
//
// Every helper records a problem in [Errors] under the input's public name
// instead of stopping, so the client gets all of them at once in a 422
// response (web.Invalid).
package bind

import (
	"encoding"
	"encoding/json/jsontext"
	"maps"
	"math"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/smxgit/tenon/web"
)

// Errors collects problems by field name. The zero value is ready to use.
type Errors struct {
	fields map[string]string
	path   bool // a path parameter could not be read
}

// Add records msg for field; the first problem of a field wins.
func (e *Errors) Add(field, msg string) {
	if e.fields == nil {
		e.fields = make(map[string]string)
	}
	if _, ok := e.fields[field]; !ok {
		e.fields[field] = msg
	}
}

// Has reports whether field already has a problem.
func (e *Errors) Has(field string) bool {
	_, ok := e.fields[field]
	return ok
}

// Err returns nil when nothing was recorded, else a 422 web.Invalid error,
// or a 404 when a path parameter is malformed: no resource has that path.
func (e *Errors) Err() error {
	if e.path {
		return web.NotFound("no resource at this path")
	}
	if len(e.fields) == 0 {
		return nil
	}
	return web.Invalid(maps.Clone(e.fields))
}

// Value is a raw input value and whether the request carried it.
type Value struct {
	Raw  string
	Set  bool
	path bool
}

// fail records a conversion problem with v.
func (e *Errors) fail(field, msg string, v Value) {
	if v.path {
		e.path = true
	}
	e.Add(field, msg)
}

// Or returns v, or def when v is absent or empty. An empty def keeps v.
func (v Value) Or(def string) Value {
	if (!v.Set || v.Raw == "") && def != "" {
		return Value{Raw: def, Set: true, path: v.path}
	}
	return v
}

// Trim removes leading and trailing white space.
func (v Value) Trim() Value {
	v.Raw = strings.TrimSpace(v.Raw)
	return v
}

// Path returns the path wildcard name.
func Path(r *http.Request, name string) Value {
	s := r.PathValue(name)
	return Value{Raw: s, Set: s != "", path: true}
}

// Query returns the first query parameter name.
func Query(r *http.Request, name string) Value {
	q := r.URL.Query()
	return Value{Raw: q.Get(name), Set: q.Has(name)}
}

// QueryAll returns every value of the query parameter name.
func QueryAll(r *http.Request, name string) []string {
	return r.URL.Query()[name]
}

// Form returns the form field name, from the body (urlencoded or multipart)
// or else the query string.
func Form(r *http.Request, name string) Value {
	s := r.FormValue(name) // parses the form, within the body limit
	_, set := r.Form[name]
	return Value{Raw: s, Set: set}
}

// FormAll returns every value of the form field name.
func FormAll(r *http.Request, name string) []string {
	_ = r.FormValue(name)
	return r.Form[name]
}

// Header returns the request header name.
func Header(r *http.Request, name string) Value {
	vs := r.Header.Values(name)
	if len(vs) == 0 {
		return Value{}
	}
	return Value{Raw: vs[0], Set: true}
}

// Cookie returns the value of the cookie name.
func Cookie(r *http.Request, name string) Value {
	c, err := r.Cookie(name)
	if err != nil {
		return Value{}
	}
	return Value{Raw: c.Value, Set: true}
}

// HasBody reports whether the request carries a body to decode.
func HasBody(r *http.Request) bool {
	return r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0
}

// JSON decodes the JSON body into v; see web.DecodeJSON.
func JSON[T any](r *http.Request, v *T) error { return web.DecodeJSON(r, v) }

// JSONBody reads a JSON request body with decode, a decoder written by
// tenon generate, under the rules of [web.DecodeJSON].
func JSONBody(r *http.Request, decode func(dec *jsontext.Decoder) error) error {
	return web.DecodeJSONWith(r, decode)
}

// String sets *dst from v when present.
func String[T ~string](_ *Errors, _ string, dst *T, v Value) {
	if v.Set {
		*dst = T(v.Raw)
	}
}

// Strings sets *dst from a list of values when there is one.
func Strings[T ~string](_ *Errors, _ string, dst *[]T, vs []string) {
	if len(vs) == 0 {
		return
	}
	out := make([]T, len(vs))
	for i, s := range vs {
		out[i] = T(s)
	}
	*dst = out
}

// Int parses a signed integer into *dst when v is present and not empty.
func Int[T ~int | ~int8 | ~int16 | ~int32 | ~int64](e *Errors, field string, dst *T, v Value) {
	if !v.Set || v.Raw == "" {
		return
	}
	n, err := strconv.ParseInt(v.Raw, 10, 64)
	if err != nil {
		e.fail(field, "must be an integer", v)
		return
	}
	if int64(T(n)) != n {
		e.fail(field, "is out of range", v)
		return
	}
	*dst = T(n)
}

// Uint parses an unsigned integer into *dst when v is present and not
// empty.
func Uint[T ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64](e *Errors, field string, dst *T, v Value) {
	if !v.Set || v.Raw == "" {
		return
	}
	n, err := strconv.ParseUint(v.Raw, 10, 64)
	if err != nil {
		e.fail(field, "must be a positive integer", v)
		return
	}
	if uint64(T(n)) != n {
		e.fail(field, "is out of range", v)
		return
	}
	*dst = T(n)
}

// Float parses a number into *dst when v is present and not empty. NaN and
// infinities are refused.
func Float[T ~float32 | ~float64](e *Errors, field string, dst *T, v Value) {
	if !v.Set || v.Raw == "" {
		return
	}
	n, err := strconv.ParseFloat(v.Raw, 64)
	if err != nil || n != n || math.IsInf(float64(T(n)), 0) {
		e.fail(field, "must be a number", v)
		return
	}
	*dst = T(n)
}

// Bool parses a boolean into *dst. A present empty value (an HTML checkbox
// sends "on") and "on" count as true.
func Bool[T ~bool](e *Errors, field string, dst *T, v Value) {
	if !v.Set {
		return
	}
	switch strings.ToLower(v.Raw) {
	case "", "on", "yes":
		*dst = true
		return
	case "off", "no":
		*dst = false
		return
	}
	b, err := strconv.ParseBool(v.Raw)
	if err != nil {
		e.fail(field, "must be true or false", v)
		return
	}
	*dst = T(b)
}

// Duration parses a Go duration ("1m30s") into *dst.
func Duration(e *Errors, field string, dst *time.Duration, v Value) {
	if !v.Set || v.Raw == "" {
		return
	}
	d, err := time.ParseDuration(v.Raw)
	if err != nil {
		e.fail(field, "must be a duration such as 90s or 1h", v)
		return
	}
	*dst = d
}

// UUID parses a UUID into *dst.
func UUID(e *Errors, field string, dst *uuid.UUID, v Value) {
	if !v.Set || v.Raw == "" {
		return
	}
	id, err := uuid.Parse(v.Raw)
	if err != nil {
		e.fail(field, "must be a UUID", v)
		return
	}
	*dst = id
}

// Text decodes v into dst through its UnmarshalText method, for any other
// type (time.Time, netip.Addr, application types...).
func Text(e *Errors, field string, dst encoding.TextUnmarshaler, v Value) {
	if !v.Set || v.Raw == "" {
		return
	}
	if err := dst.UnmarshalText([]byte(v.Raw)); err != nil {
		e.fail(field, "is not valid", v)
	}
}

// Required records a problem when v is the zero value (empty string, 0,
// false).
func Required[T comparable](e *Errors, field string, v T) {
	var zero T
	if v == zero {
		e.Add(field, "is required")
	}
}

// RequiredItems records a problem when the list is empty.
func RequiredItems[T any](e *Errors, field string, v []T) {
	if len(v) == 0 {
		e.Add(field, "is required")
	}
}

// MinLen records a problem when s has fewer than n characters.
func MinLen[T ~string](e *Errors, field string, s T, n int) {
	if s != "" && utf8.RuneCountInString(string(s)) < n {
		e.Add(field, "at least "+strconv.Itoa(n)+" characters")
	}
}

// MaxLen records a problem when s has more than n characters.
func MaxLen[T ~string](e *Errors, field string, s T, n int) {
	if utf8.RuneCountInString(string(s)) > n {
		e.Add(field, "at most "+strconv.Itoa(n)+" characters")
	}
}

// Len records a problem when s does not have exactly n characters.
func Len[T ~string](e *Errors, field string, s T, n int) {
	if s != "" && utf8.RuneCountInString(string(s)) != n {
		e.Add(field, "exactly "+strconv.Itoa(n)+" characters")
	}
}

// MinInt records a problem when v is below n; the generated code converts
// the field to int64.
func MinInt(e *Errors, field string, v, n int64) {
	if v < n {
		e.Add(field, "at least "+strconv.FormatInt(n, 10))
	}
}

// MaxInt records a problem when v is above n.
func MaxInt(e *Errors, field string, v, n int64) {
	if v > n {
		e.Add(field, "at most "+strconv.FormatInt(n, 10))
	}
}

// MinUint records a problem when v is below n.
func MinUint(e *Errors, field string, v, n uint64) {
	if v < n {
		e.Add(field, "at least "+strconv.FormatUint(n, 10))
	}
}

// MaxUint records a problem when v is above n.
func MaxUint(e *Errors, field string, v, n uint64) {
	if v > n {
		e.Add(field, "at most "+strconv.FormatUint(n, 10))
	}
}

// MinFloat records a problem when v is below n.
func MinFloat(e *Errors, field string, v, n float64) {
	if v < n {
		e.Add(field, "at least "+strconv.FormatFloat(n, 'g', -1, 64))
	}
}

// MaxFloat records a problem when v is above n.
func MaxFloat(e *Errors, field string, v, n float64) {
	if v > n {
		e.Add(field, "at most "+strconv.FormatFloat(n, 'g', -1, 64))
	}
}

// MinItems records a problem when the list has fewer than n items.
func MinItems[T any](e *Errors, field string, v []T, n int) {
	if len(v) < n {
		e.Add(field, "at least "+strconv.Itoa(n)+" items")
	}
}

// MaxItems records a problem when the list has more than n items.
func MaxItems[T any](e *Errors, field string, v []T, n int) {
	if len(v) > n {
		e.Add(field, "at most "+strconv.Itoa(n)+" items")
	}
}

// Email records a problem when s is not empty and not a bare email address.
func Email[T ~string](e *Errors, field string, s T) {
	if s == "" {
		return
	}
	a, err := mail.ParseAddress(string(s))
	if err != nil || a.Address != string(s) || a.Name != "" {
		e.Add(field, "must be an email address")
	}
}

// OneOf records a problem when v is not empty and not one of the choices.
func OneOf[T comparable](e *Errors, field string, v T, choices ...T) {
	var zero T
	if v != zero && !slices.Contains(choices, v) {
		e.Add(field, "is not an allowed value")
	}
}
