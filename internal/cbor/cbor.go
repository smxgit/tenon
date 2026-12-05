// Package cbor decodes the subset of CBOR (RFC 8949) that WebAuthn uses:
// integers, byte and text strings, arrays, maps, booleans and null, with
// definite lengths only. It rejects floats, tags, indefinite lengths,
// duplicate map keys and non-shortest integer encodings, and bounds depth
// and sizes, so that hostile input cannot cost much.
package cbor

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"unicode/utf8"
)

// Kind is the type of a decoded value.
type Kind int

// Kinds.
const (
	Int Kind = iota // Int holds the value (negative or not)
	Bytes
	Text
	Array
	Map
	Bool
	Null
)

// Value is a decoded item.
type Value struct {
	Kind  Kind
	Int   int64
	Bytes []byte // Bytes and Text
	Bool  bool
	Items []Value // Array
	Pairs []Pair  // Map, in encoded order
}

// Pair is a map entry.
type Pair struct{ Key, Value Value }

const (
	maxDepth = 16
	maxItems = 1024
)

// ErrTrailing reports bytes after the first item, see [Decode].
var ErrTrailing = errors.New("cbor: trailing data")

// Decode reads one item from b and returns the bytes that follow it.
func Decode(b []byte) (Value, []byte, error) {
	d := decoder{b: b}
	v, err := d.item(0)
	if err != nil {
		return Value{}, nil, err
	}
	return v, d.b[d.off:], nil
}

// DecodeAll reads exactly one item.
func DecodeAll(b []byte) (Value, error) {
	v, rest, err := Decode(b)
	if err == nil && len(rest) > 0 {
		err = ErrTrailing
	}
	return v, err
}

type decoder struct {
	b   []byte
	off int
}

func (d *decoder) errorf(format string, args ...any) error {
	return fmt.Errorf("cbor: offset %d: %s", d.off, fmt.Sprintf(format, args...))
}

// head reads the initial byte and argument.
func (d *decoder) head() (major byte, arg uint64, err error) {
	if d.off >= len(d.b) {
		return 0, 0, d.errorf("unexpected end")
	}
	ib := d.b[d.off]
	d.off++
	major, info := ib>>5, ib&0x1f
	n := 0
	switch {
	case info < 24:
		return major, uint64(info), nil
	case info == 24:
		n = 1
	case info == 25:
		n = 2
	case info == 26:
		n = 4
	case info == 27:
		n = 8
	default:
		return 0, 0, d.errorf("indefinite length or reserved value %d", info)
	}
	if len(d.b)-d.off < n {
		return 0, 0, d.errorf("unexpected end")
	}
	p := d.b[d.off : d.off+n]
	d.off += n
	switch n {
	case 1:
		arg = uint64(p[0])
	case 2:
		arg = uint64(binary.BigEndian.Uint16(p))
	case 4:
		arg = uint64(binary.BigEndian.Uint32(p))
	case 8:
		arg = binary.BigEndian.Uint64(p)
	}
	// Shortest form only (deterministic encoding, RFC 8949 4.2.1).
	if major != 7 && (n == 1 && arg < 24 || n == 2 && arg <= 0xff || n == 4 && arg <= 0xffff || n == 8 && arg <= 0xffffffff) {
		return 0, 0, d.errorf("integer not in shortest form")
	}
	return major, arg, nil
}

func (d *decoder) item(depth int) (Value, error) {
	if depth > maxDepth {
		return Value{}, d.errorf("nested too deep")
	}
	major, arg, err := d.head()
	if err != nil {
		return Value{}, err
	}
	switch major {
	case 0:
		if arg > 1<<63-1 {
			return Value{}, d.errorf("integer out of range")
		}
		return Value{Kind: Int, Int: int64(arg)}, nil
	case 1:
		if arg > 1<<63-1 {
			return Value{}, d.errorf("integer out of range")
		}
		return Value{Kind: Int, Int: -1 - int64(arg)}, nil
	case 2, 3:
		if arg > uint64(len(d.b)-d.off) {
			return Value{}, d.errorf("string longer than the input")
		}
		s := d.b[d.off : d.off+int(arg)]
		d.off += int(arg)
		if major == 3 {
			if !utf8.Valid(s) {
				return Value{}, d.errorf("text string is not UTF-8")
			}
			return Value{Kind: Text, Bytes: s}, nil
		}
		return Value{Kind: Bytes, Bytes: s}, nil
	case 4:
		if arg > maxItems || arg > uint64(len(d.b)-d.off) {
			return Value{}, d.errorf("array of %d items is too long", arg)
		}
		v := Value{Kind: Array, Items: make([]Value, 0, arg)}
		for range arg {
			it, err := d.item(depth + 1)
			if err != nil {
				return Value{}, err
			}
			v.Items = append(v.Items, it)
		}
		return v, nil
	case 5:
		if arg > maxItems || 2*arg > uint64(len(d.b)-d.off) {
			return Value{}, d.errorf("map of %d entries is too long", arg)
		}
		v := Value{Kind: Map, Pairs: make([]Pair, 0, arg)}
		var keys [][]byte
		for range arg {
			start := d.off
			k, err := d.item(depth + 1)
			if err != nil {
				return Value{}, err
			}
			if k.Kind != Int && k.Kind != Text {
				return Value{}, d.errorf("map key must be an integer or text")
			}
			raw := d.b[start:d.off]
			for _, prev := range keys {
				if bytes.Equal(prev, raw) {
					return Value{}, d.errorf("duplicate map key")
				}
			}
			keys = append(keys, raw)
			val, err := d.item(depth + 1)
			if err != nil {
				return Value{}, err
			}
			v.Pairs = append(v.Pairs, Pair{k, val})
		}
		return v, nil
	case 6:
		return Value{}, d.errorf("tags are not supported")
	default: // 7
		switch arg {
		case 20, 21:
			return Value{Kind: Bool, Bool: arg == 21}, nil
		case 22:
			return Value{Kind: Null}, nil
		}
		return Value{}, d.errorf("simple value or float %d is not supported", arg)
	}
}

// Get returns the value of the map entry whose key is the integer k.
func (v Value) Get(k int64) (Value, bool) {
	for _, p := range v.Pairs {
		if p.Key.Kind == Int && p.Key.Int == k {
			return p.Value, true
		}
	}
	return Value{}, false
}

// GetText returns the value of the map entry whose key is the text k.
func (v Value) GetText(k string) (Value, bool) {
	for _, p := range v.Pairs {
		if p.Key.Kind == Text && string(p.Key.Bytes) == k {
			return p.Value, true
		}
	}
	return Value{}, false
}

// Encoder writes CBOR, for tests and for authenticator data that Tenon
// builds itself. Integers use the shortest form.
type Encoder struct{ bytes.Buffer }

func (e *Encoder) head(major byte, arg uint64) {
	switch {
	case arg < 24:
		e.WriteByte(major<<5 | byte(arg))
	case arg <= 0xff:
		e.WriteByte(major<<5 | 24)
		e.WriteByte(byte(arg))
	case arg <= 0xffff:
		e.WriteByte(major<<5 | 25)
		e.Write(binary.BigEndian.AppendUint16(nil, uint16(arg)))
	case arg <= 0xffffffff:
		e.WriteByte(major<<5 | 26)
		e.Write(binary.BigEndian.AppendUint32(nil, uint32(arg)))
	default:
		e.WriteByte(major<<5 | 27)
		e.Write(binary.BigEndian.AppendUint64(nil, arg))
	}
}

// Int writes an integer.
func (e *Encoder) Int(v int64) {
	if v >= 0 {
		e.head(0, uint64(v))
	} else {
		e.head(1, uint64(-1-v))
	}
}

// ByteString writes a byte string. (Bytes, from the embedded buffer,
// returns what was written.)
func (e *Encoder) ByteString(b []byte) { e.head(2, uint64(len(b))); e.Write(b) }

// Text writes a text string.
func (e *Encoder) Text(s string) { e.head(3, uint64(len(s))); e.WriteString(s) }

// Array starts an array of n items.
func (e *Encoder) Array(n int) { e.head(4, uint64(n)) }

// Map starts a map of n entries.
func (e *Encoder) Map(n int) { e.head(5, uint64(n)) }
