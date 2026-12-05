// Package jsonc holds the helpers that the JSON codecs written by tenon
// generate call. They read and write encoding/json/v2 tokens with the same
// rules as json.Marshal and json.Unmarshal, without reflection.
//
// Applications do not call this package directly.
package jsonc

import (
	"encoding"
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

// Error is a JSON value that does not fit its Go type.
type Error struct {
	// Pointer is the JSON Pointer of the value, from jsontext.
	Pointer jsontext.Pointer
	// Kind is the kind of JSON value found, or 0 for a value of the right
	// kind but out of range.
	Kind jsontext.Kind
	// GoType is the Go type expected.
	GoType string
	// Err is the cause, if any.
	Err error
}

func (e *Error) Error() string {
	what := "JSON value"
	if e.Kind != 0 {
		what = "JSON " + kindName(e.Kind)
	}
	msg := fmt.Sprintf("jsonc: cannot unmarshal %s into Go %s", what, e.GoType)
	if e.Pointer != "" {
		msg += " within " + strconv.Quote(string(e.Pointer))
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *Error) Unwrap() error { return e.Err }

func kindName(k jsontext.Kind) string {
	switch k {
	case 'n':
		return "null"
	case 't', 'f':
		return "boolean"
	case '"':
		return "string"
	case '0':
		return "number"
	case '{':
		return "object"
	case '[':
		return "array"
	}
	return "value"
}

// TypeError reports a value of kind k where goType was expected. The value
// is skipped so that the error names its position.
func TypeError(dec *jsontext.Decoder, k jsontext.Kind, goType string) error {
	ptr := dec.StackPointer()
	if err := dec.SkipValue(); err != nil {
		return err
	}
	return &Error{Pointer: ptr, Kind: k, GoType: goType}
}

// Null consumes a JSON null if it comes next and reports whether it did.
func Null(dec *jsontext.Decoder) (bool, error) {
	if dec.PeekKind() != 'n' {
		return false, nil
	}
	_, err := dec.ReadToken()
	return true, err
}

// ReadBool reads a JSON boolean.
func ReadBool(dec *jsontext.Decoder) (bool, error) {
	switch k := dec.PeekKind(); k {
	case 't', 'f':
		tok, err := dec.ReadToken()
		if err != nil {
			return false, err
		}
		return tok.Bool(), nil
	case 0:
		_, err := dec.ReadToken()
		return false, err
	default:
		return false, TypeError(dec, k, "bool")
	}
}

// ReadString reads a JSON string.
func ReadString(dec *jsontext.Decoder, goType string) (string, error) {
	switch k := dec.PeekKind(); k {
	case '"':
		tok, err := dec.ReadToken()
		if err != nil {
			return "", err
		}
		return tok.String(), nil
	case 0:
		_, err := dec.ReadToken()
		return "", err
	default:
		return "", TypeError(dec, k, goType)
	}
}

// number reads the text of a JSON number.
func number(dec *jsontext.Decoder, goType string) (jsontext.Value, jsontext.Pointer, error) {
	switch k := dec.PeekKind(); k {
	case '0':
		ptr := dec.StackPointer()
		v, err := dec.ReadValue()
		return v, ptr, err
	case 0:
		_, err := dec.ReadToken()
		return nil, "", err
	default:
		return nil, "", TypeError(dec, k, goType)
	}
}

// ReadInt reads a JSON integer that fits in bits bits. A fraction or an
// exponent is refused, as json.Unmarshal does.
func ReadInt(dec *jsontext.Decoder, bits int, goType string) (int64, error) {
	v, ptr, err := number(dec, goType)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(string(v), 10, bits)
	if err != nil {
		return 0, &Error{Pointer: ptr, Kind: '0', GoType: goType, Err: numErr(err)}
	}
	return n, nil
}

// ReadUint reads a non-negative JSON integer that fits in bits bits.
func ReadUint(dec *jsontext.Decoder, bits int, goType string) (uint64, error) {
	v, ptr, err := number(dec, goType)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseUint(string(v), 10, bits)
	if err != nil {
		return 0, &Error{Pointer: ptr, Kind: '0', GoType: goType, Err: numErr(err)}
	}
	return n, nil
}

// ReadFloat reads a JSON number as a float of bits bits; out of range
// values are refused.
func ReadFloat(dec *jsontext.Decoder, bits int, goType string) (float64, error) {
	v, ptr, err := number(dec, goType)
	if err != nil {
		return 0, err
	}
	f, err := strconv.ParseFloat(string(v), bits)
	if err != nil {
		return 0, &Error{Pointer: ptr, Kind: '0', GoType: goType, Err: numErr(err)}
	}
	return f, nil
}

func numErr(err error) error {
	if ne, ok := errors.AsType[*strconv.NumError](err); ok {
		return ne.Err
	}
	return err
}

// ReadBytes reads a JSON string holding standard, padded base64.
func ReadBytes(dec *jsontext.Decoder, goType string) ([]byte, error) {
	if dec.PeekKind() != '"' {
		s, err := ReadString(dec, goType)
		return []byte(s), err
	}
	ptr := dec.StackPointer()
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	b, err := base64.StdEncoding.DecodeString(tok.String())
	if err != nil {
		return nil, &Error{Pointer: ptr, Kind: '"', GoType: goType, Err: err}
	}
	return b, nil
}

// WriteBytes writes b as a JSON string in standard, padded base64.
func WriteBytes(enc *jsontext.Encoder, b []byte) error {
	return enc.WriteToken(jsontext.String(base64.StdEncoding.EncodeToString(b)))
}

// WriteFloat writes f with the shortest representation that reads back as
// the same float of bits bits, as json.Marshal does. NaN and infinities
// are refused.
func WriteFloat(enc *jsontext.Encoder, f float64, bits int) error {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return fmt.Errorf("jsonc: cannot marshal %v: not a finite number", f)
	}
	if bits == 64 {
		return enc.WriteToken(jsontext.Float(f))
	}
	return enc.WriteValue(appendFloat(nil, f, bits))
}

// appendFloat formats like ECMAScript Number.prototype.toString, the format
// of encoding/json.
func appendFloat(b []byte, f float64, bits int) []byte {
	if f == 0 {
		return append(b, '0') // and -0
	}
	format := byte('f')
	if abs := math.Abs(f); abs != 0 && (bits == 64 && (abs < 1e-6 || abs >= 1e21) ||
		bits == 32 && (float32(abs) < 1e-6 || float32(abs) >= 1e21)) {
		format = 'e'
	}
	b = strconv.AppendFloat(b, f, format, -1, bits)
	if format == 'e' {
		// clean up e-09 to e-9
		n := len(b)
		if n >= 4 && b[n-4] == 'e' && b[n-3] == '-' && b[n-2] == '0' {
			b[n-2] = b[n-1]
			b = b[:n-1]
		}
	}
	return b
}

// BeginObject reads the start of a JSON object. It returns false, with no
// error, for a null.
func BeginObject(dec *jsontext.Decoder, goType string) (bool, error) {
	return begin(dec, '{', goType)
}

// BeginArray reads the start of a JSON array. It returns false, with no
// error, for a null.
func BeginArray(dec *jsontext.Decoder, goType string) (bool, error) {
	return begin(dec, '[', goType)
}

func begin(dec *jsontext.Decoder, want jsontext.Kind, goType string) (bool, error) {
	switch k := dec.PeekKind(); k {
	case want:
		_, err := dec.ReadToken()
		return err == nil, err
	case 'n':
		_, err := dec.ReadToken()
		return false, err
	case 0:
		_, err := dec.ReadToken()
		return false, err
	default:
		return false, TypeError(dec, k, goType)
	}
}

// More reports whether an object or array has another member, and reads
// its end when it has none.
func More(dec *jsontext.Decoder) (bool, error) {
	switch dec.PeekKind() {
	case '}', ']':
		_, err := dec.ReadToken()
		return false, err
	case 0:
		_, err := dec.ReadToken()
		return false, err
	}
	return true, nil
}

// Name reads the name of an object member.
func Name(dec *jsontext.Decoder) (string, error) {
	tok, err := dec.ReadToken()
	if err != nil {
		return "", err
	}
	return tok.String(), nil
}

// Unknown handles a member the Go type does not have: an error when the
// json.RejectUnknownMembers option is set, as for request bodies, else the
// value is skipped.
func Unknown(dec *jsontext.Decoder, name, goType string) error {
	if reject, _ := json.GetOption(dec.Options(), json.RejectUnknownMembers); reject {
		ptr := dec.StackPointer()
		if err := dec.SkipValue(); err != nil {
			return err
		}
		return &Error{Pointer: ptr, GoType: goType, Err: fmt.Errorf("unknown object member name %q", name)}
	}
	return dec.SkipValue()
}

// Sorted reports whether map keys must be sorted (json.Deterministic).
func Sorted(enc *jsontext.Encoder) bool {
	v, _ := json.GetOption(enc.Options(), json.Deterministic)
	return v
}

// WriteText writes the result of MarshalText as a JSON string.
func WriteText(enc *jsontext.Encoder, m encoding.TextMarshaler) error {
	b, err := m.MarshalText()
	if err != nil {
		return err
	}
	return enc.WriteToken(jsontext.String(string(b)))
}

// ReadText reads a JSON string into UnmarshalText.
func ReadText(dec *jsontext.Decoder, u encoding.TextUnmarshaler, goType string) error {
	if dec.PeekKind() != '"' {
		_, err := ReadString(dec, goType)
		return err
	}
	ptr := dec.StackPointer()
	tok, err := dec.ReadToken()
	if err != nil {
		return err
	}
	if err := u.UnmarshalText([]byte(tok.String())); err != nil {
		return &Error{Pointer: ptr, Kind: '"', GoType: goType, Err: err}
	}
	return nil
}

// WriteJSON writes the result of MarshalJSON.
func WriteJSON(enc *jsontext.Encoder, m json.Marshaler) error {
	b, err := m.MarshalJSON()
	if err != nil {
		return err
	}
	return enc.WriteValue(b)
}

// ReadJSON reads one JSON value into UnmarshalJSON.
func ReadJSON(dec *jsontext.Decoder, u json.Unmarshaler) error {
	v, err := dec.ReadValue()
	if err != nil {
		return err
	}
	return u.UnmarshalJSON(v.Clone())
}

// WriteTime writes t in RFC 3339 with nanoseconds, the default format of
// encoding/json/v2, which refuses years outside 0 to 9999.
func WriteTime(enc *jsontext.Encoder, t time.Time) error {
	if y := t.Year(); y < 0 || y > 9999 {
		return fmt.Errorf("jsonc: cannot marshal time.Time: year %d outside of [0,9999]", y)
	}
	var buf [len(time.RFC3339Nano) + 8]byte
	return enc.WriteToken(jsontext.String(string(t.AppendFormat(buf[:0], time.RFC3339Nano))))
}

// ReadTime reads an RFC 3339 time, as encoding/json/v2 does.
func ReadTime(dec *jsontext.Decoder) (time.Time, error) {
	ptr := dec.StackPointer()
	s, err := ReadString(dec, "time.Time")
	if err != nil {
		return time.Time{}, err
	}
	t, err := time.Parse(time.RFC3339, s)
	if err == nil && !strictRFC3339(s) {
		err = fmt.Errorf("parsing time %q: not RFC 3339", s)
	}
	if err != nil {
		return time.Time{}, &Error{Pointer: ptr, Kind: '"', GoType: "time.Time", Err: err}
	}
	return t, nil
}

// strictRFC3339 checks the shape time.Parse lets through: two-digit
// fields, an optional fraction, then Z or a numeric offset.
func strictRFC3339(s string) bool {
	digits := func(s string) bool {
		for i := range len(s) {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		}
		return s != ""
	}
	if len(s) < len("2006-01-02T15:04:05Z") || !digits(s[0:4]) || s[4] != '-' || !digits(s[5:7]) || s[7] != '-' ||
		!digits(s[8:10]) || s[10] != 'T' || !digits(s[11:13]) || s[13] != ':' || !digits(s[14:16]) || s[16] != ':' ||
		!digits(s[17:19]) {
		return false
	}
	rest := s[19:]
	if rest[0] == '.' {
		i := 1
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i == 1 {
			return false
		}
		rest = rest[i:]
	}
	if rest == "Z" {
		return true
	}
	return len(rest) == 6 && (rest[0] == '+' || rest[0] == '-') && digits(rest[1:3]) && rest[3] == ':' && digits(rest[4:6]) &&
		rest[1:3] <= "23" && rest[4:6] <= "59"
}

// ParseInt parses a map key as encoding/json/v2 does: the syntax of a JSON
// integer, without leading zeros or a plus sign.
func ParseInt(s string, bits int) (int64, error) {
	if !integer(s, true) {
		return 0, strconv.ErrSyntax
	}
	n, err := strconv.ParseInt(s, 10, bits)
	return n, numErr(err)
}

// ParseUint parses a map key of an unsigned type, see [ParseInt].
func ParseUint(s string, bits int) (uint64, error) {
	if !integer(s, false) {
		return 0, strconv.ErrSyntax
	}
	n, err := strconv.ParseUint(s, 10, bits)
	return n, numErr(err)
}

func integer(s string, signed bool) bool {
	if signed && strings.HasPrefix(s, "-") {
		s = s[1:]
	}
	if s == "" || s[0] == '0' && len(s) > 1 {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
