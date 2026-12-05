package web

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"
	"uuid"
)

// The helpers below read request inputs without reflection, for use in Bind
// methods. Their errors are 400 [Error] values that name the input.

// PathString returns the path wildcard name. It fails if the value is empty.
func PathString(r *http.Request, name string) (string, error) {
	v := r.PathValue(name)
	if v == "" {
		return "", BadRequest(fmt.Sprintf("path parameter %s is missing", name))
	}
	return v, nil
}

// PathInt returns the path wildcard name as an int64.
func PathInt(r *http.Request, name string) (int64, error) {
	v, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, BadRequest(fmt.Sprintf("path parameter %s must be an integer", name))
	}
	return v, nil
}

// PathUUID returns the path wildcard name as a UUID.
func PathUUID(r *http.Request, name string) (uuid.UUID, error) {
	v, err := uuid.Parse(r.PathValue(name))
	if err != nil {
		return uuid.UUID{}, BadRequest(fmt.Sprintf("path parameter %s must be a UUID", name))
	}
	return v, nil
}

// QueryString returns the query parameter name, or def when it is absent.
func QueryString(r *http.Request, name, def string) string {
	if q := r.URL.Query(); q.Has(name) {
		return q.Get(name)
	}
	return def
}

// QueryInt returns the query parameter name as an int, or def when it is
// absent or empty.
func QueryInt(r *http.Request, name string, def int) (int, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil {
		return 0, BadRequest(fmt.Sprintf("query parameter %s must be an integer", name))
	}
	return v, nil
}

// QueryBool returns the query parameter name as a bool (true, false, 1, 0),
// or def when it is absent or empty.
func QueryBool(r *http.Request, name string, def bool) (bool, error) {
	s := r.URL.Query().Get(name)
	if s == "" {
		return def, nil
	}
	v, err := strconv.ParseBool(s)
	if err != nil {
		return false, BadRequest(fmt.Sprintf("query parameter %s must be true or false", name))
	}
	return v, nil
}

// FormString returns the form field name from the body (urlencoded or
// multipart) or the query.
func FormString(r *http.Request, name string) string {
	return r.FormValue(name)
}

// DecodeJSON decodes a JSON request body into v. The Content-Type must be
// application/json; unknown fields, duplicate names and trailing data are
// rejected. The router's body size limit applies. A codec registered with
// [RegisterJSON] decodes v without reflection.
func DecodeJSON[T any](r *http.Request, v *T) error {
	if c := lookupJSON[T](); c != nil && c.Decode != nil {
		return DecodeJSONWith(r, func(dec *jsontext.Decoder) error { return c.Decode(dec, v) })
	}
	return DecodeJSONWith(r, func(dec *jsontext.Decoder) error { return json.UnmarshalDecode(dec, v) })
}

// DecodeJSONWith checks and reads a JSON request body as [DecodeJSON]
// does, with decode reading its single value. The decoder rejects unknown
// members (json.RejectUnknownMembers) and duplicate names.
func DecodeJSONWith(r *http.Request, decode func(dec *jsontext.Decoder) error) error {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" {
		return NewError(http.StatusUnsupportedMediaType, "unsupported_media_type", "the request body must be application/json")
	}
	dec := jsontext.NewDecoder(r.Body, json.RejectUnknownMembers(true))
	err = decode(dec)
	if err == nil {
		// Trailing data after the value is refused.
		if _, terr := dec.ReadToken(); !errors.Is(terr, io.EOF) {
			err = cmp.Or(terr, errors.New("trailing data after the JSON value"))
		}
	}
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return err
	}
	return BadRequest("the request body is not valid JSON for this endpoint").WithCause(err)
}
