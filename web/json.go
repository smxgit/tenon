package web

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"sync"
)

// JSONCodec encodes and decodes values of T without reflection. tenon
// generate writes one for every type a handler reads from or writes to a
// JSON body, and registers it with [RegisterJSON].
type JSONCodec[T any] struct {
	Encode func(enc *jsontext.Encoder, v *T) error
	Decode func(dec *jsontext.Decoder, v *T) error
	// Reflective is set when the codec falls back to encoding/json/v2 for
	// part of the value, an interface field for instance.
	Reflective bool
	// Schema describes the JSON of T, for the OpenAPI document.
	Schema *Schema
}

// typeKey is a distinct comparable key for each T, so that the registry
// needs no reflect.Type.
type typeKey[T any] struct{}

var jsonCodecs sync.Map // typeKey[T] -> *JSONCodec[T]

// RegisterJSON records the codec of T. Generated code calls it from an
// init function; the first registration of a type wins.
func RegisterJSON[T any](c JSONCodec[T]) {
	jsonCodecs.LoadOrStore(typeKey[T]{}, &c)
}

// lookupJSON returns the codec of T, if one was registered.
func lookupJSON[T any]() *JSONCodec[T] {
	c, ok := jsonCodecs.Load(typeKey[T]{})
	if !ok {
		return nil
	}
	return c.(*JSONCodec[T])
}

// jsonResponse are the options of JSON response bodies. <, > and & are
// escaped (<...), as encoding/json v1 did and v2 no longer does: a
// response copied into an HTML page (a script element, an attribute)
// then cannot close it and inject markup.
var jsonResponse = jsontext.EscapeForHTML(true)

// jsonWriter is a pooled encoder and its buffer.
type jsonWriter struct {
	buf bytes.Buffer
	enc jsontext.Encoder
}

var jsonWriters = sync.Pool{New: func() any { return new(jsonWriter) }}

// encodeJSON returns an encoder of T for response bodies: the registered
// codec, else a JSONMarshalerTo implementation, else encoding/json/v2,
// which uses reflection. reflective reports the last case.
func encodeJSON[T any]() (encode func(*jsontext.Encoder, *T) error, reflective bool) {
	if c := lookupJSON[T](); c != nil && c.Encode != nil {
		return c.Encode, c.Reflective
	}
	var zero T
	if _, ok := any(&zero).(json.MarshalerTo); ok {
		w, wraps := any(zero).(interface{ reflectiveJSON() bool })
		return func(enc *jsontext.Encoder, v *T) error { return any(v).(json.MarshalerTo).MarshalJSONTo(enc) },
			wraps && w.reflectiveJSON()
	}
	return func(enc *jsontext.Encoder, v *T) error { return json.MarshalEncode(enc, v) }, true
}

// marshalJSON encodes v with encode into a pooled buffer and passes the
// bytes, followed by a newline, to write. The bytes are only valid during
// write.
func marshalJSON[T any](encode func(*jsontext.Encoder, *T) error, v *T, write func([]byte) error) error {
	jw := jsonWriters.Get().(*jsonWriter)
	defer func() {
		if jw.buf.Cap() <= 64<<10 {
			jw.buf.Reset()
			jsonWriters.Put(jw)
		}
	}()
	jw.buf.Reset()
	jw.enc.Reset(&jw.buf, jsonResponse)
	if err := encode(&jw.enc, v); err != nil {
		return err
	}
	// The encoder ends each top-level value with a newline.
	return write(jw.buf.Bytes())
}

// noBody reports an output sent without a body.
func noBody[T any]() bool {
	var zero T
	_, ok := any(zero).(NoContent)
	return ok
}

// Codecs of the basic types a handler may return as is.
func init() {
	RegisterJSON(JSONCodec[string]{
		Schema: &Schema{JSON: `{"type":"string"}`},
		Encode: func(enc *jsontext.Encoder, v *string) error { return enc.WriteToken(jsontext.String(*v)) },
	})
	RegisterJSON(JSONCodec[bool]{
		Schema: &Schema{JSON: `{"type":"boolean"}`},
		Encode: func(enc *jsontext.Encoder, v *bool) error { return enc.WriteToken(jsontext.Bool(*v)) },
	})
	RegisterJSON(JSONCodec[int]{
		Schema: &Schema{JSON: `{"type":"integer","format":"int64"}`},
		Encode: func(enc *jsontext.Encoder, v *int) error { return enc.WriteToken(jsontext.Int(int64(*v))) },
	})
	RegisterJSON(JSONCodec[int64]{
		Schema: &Schema{JSON: `{"type":"integer","format":"int64"}`},
		Encode: func(enc *jsontext.Encoder, v *int64) error { return enc.WriteToken(jsontext.Int(*v)) },
	})
	RegisterJSON(JSONCodec[[]string]{
		Schema: &Schema{JSON: `{"type":"array","items":{"type":"string"}}`},
		Encode: func(enc *jsontext.Encoder, v *[]string) error {
			if err := enc.WriteToken(jsontext.BeginArray); err != nil {
				return err
			}
			for _, s := range *v {
				if err := enc.WriteToken(jsontext.String(s)); err != nil {
					return err
				}
			}
			return enc.WriteToken(jsontext.EndArray)
		},
	})
}

// Marshal encodes v as JSON with the codec registered for T, without
// reflection, or with encoding/json/v2 when there is none.
func Marshal[T any](v *T) ([]byte, error) {
	if c := lookupJSON[T](); c != nil && c.Encode != nil {
		var buf bytes.Buffer
		enc := jsontext.NewEncoder(&buf)
		if err := c.Encode(enc, v); err != nil {
			return nil, err
		}
		return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
	}
	return json.Marshal(v)
}

// Unmarshal decodes JSON into v with the codec registered for T, without
// reflection, or with encoding/json/v2 when there is none. Trailing data
// is refused.
func Unmarshal[T any](b []byte, v *T) error {
	c := lookupJSON[T]()
	if c == nil || c.Decode == nil {
		return json.Unmarshal(b, v)
	}
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	if err := c.Decode(dec, v); err != nil {
		return err
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return cmp.Or(err, errors.New("web: trailing data after the JSON value"))
	}
	return nil
}
