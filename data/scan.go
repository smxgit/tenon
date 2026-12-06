package data

import (
	"database/sql"
	"fmt"
	"strconv"
	"time"
	"uuid"
)

// database/sql converts a column to an *int64, a *bool, a **string... by
// reflection (convertAssign); only strings, bytes and times have fast
// paths. Scan destinations of the common types are wrapped here in
// scanners written without reflection, which database/sql calls before
// it would reflect. Other destinations pass through unchanged.

// fast replaces the destinations it knows by reflection-free scanners.
func fast(dest []any) []any {
	var out []any
	for i, d := range dest {
		var s sql.Scanner
		switch d := d.(type) {
		case *int64:
			s = intScanner[int64]{d}
		case *int:
			s = intScanner[int]{d}
		case *int32:
			s = intScanner[int32]{d}
		case *int16:
			s = intScanner[int16]{d}
		case *int8:
			s = intScanner[int8]{d}
		case *uint64:
			s = uintScanner[uint64]{d}
		case *uint32:
			s = uintScanner[uint32]{d}
		case *uint16:
			s = uintScanner[uint16]{d}
		case *uint8:
			s = uintScanner[uint8]{d}
		case *uint:
			s = uintScanner[uint]{d}
		case *float64:
			s = floatScanner{d}
		case *bool:
			s = boolScanner{d}
		case **string:
			s = nullable[string]{d, scanString}
		case **int64:
			s = nullable[int64]{d, func(v *int64, src any) error { return intScanner[int64]{v}.Scan(src) }}
		case **bool:
			s = nullable[bool]{d, func(v *bool, src any) error { return boolScanner{v}.Scan(src) }}
		case **float64:
			s = nullable[float64]{d, func(v *float64, src any) error { return floatScanner{v}.Scan(src) }}
		case **time.Time:
			s = nullable[time.Time]{d, scanTime}
		case *time.Time:
			// In UTC whatever the driver does (pgx gives TIMESTAMPTZ
			// in the local zone), as data writes them.
			s = funcScanner[time.Time]{d, scanTime}
		case *uuid.UUID:
			// Drivers that scan columns themselves (pgx) do not all
			// fill a uuid.UUID from text.
			s = funcScanner[uuid.UUID]{d, scanUUID}
		case **uuid.UUID:
			s = nullable[uuid.UUID]{d, scanUUID}
		default:
			continue
		}
		if out == nil {
			out = make([]any, len(dest))
			copy(out, dest)
		}
		out[i] = s
	}
	if out == nil {
		return dest
	}
	return out
}

type signed interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64
}
type unsigned interface {
	~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

func errConvert(src any, to string) error {
	return fmt.Errorf("data: cannot scan %T into %s", src, to)
}

// integer reads an integer column: drivers send int64, or text in
// MySQL's text protocol.
func integer(src any) (int64, bool, error) {
	switch v := src.(type) {
	case int64:
		return v, true, nil
	case []byte:
		n, err := strconv.ParseInt(string(v), 10, 64)
		return n, true, err
	case string:
		n, err := strconv.ParseInt(v, 10, 64)
		return n, true, err
	case bool:
		if v {
			return 1, true, nil
		}
		return 0, true, nil
	}
	return 0, false, nil
}

type intScanner[T signed] struct{ p *T }

func (s intScanner[T]) Scan(src any) error {
	n, ok, err := integer(src)
	if err != nil || !ok {
		return cmpErr(err, errConvert(src, "an integer"))
	}
	if int64(T(n)) != n {
		return fmt.Errorf("data: %d overflows the destination", n)
	}
	*s.p = T(n)
	return nil
}

type uintScanner[T unsigned] struct{ p *T }

func (s uintScanner[T]) Scan(src any) error {
	var n uint64
	switch v := src.(type) {
	case []byte, string:
		var str string
		if b, ok := v.([]byte); ok {
			str = string(b)
		} else {
			str = v.(string)
		}
		u, err := strconv.ParseUint(str, 10, 64)
		if err != nil {
			return err
		}
		n = u
	default:
		i, ok, err := integer(src)
		if err != nil || !ok {
			return cmpErr(err, errConvert(src, "an unsigned integer"))
		}
		if i < 0 {
			return fmt.Errorf("data: %d is negative", i)
		}
		n = uint64(i)
	}
	if uint64(T(n)) != n {
		return fmt.Errorf("data: %d overflows the destination", n)
	}
	*s.p = T(n)
	return nil
}

type floatScanner struct{ p *float64 }

func (s floatScanner) Scan(src any) error {
	switch v := src.(type) {
	case float64:
		*s.p = v
	case float32:
		*s.p = float64(v)
	case int64:
		*s.p = float64(v)
	case []byte:
		f, err := strconv.ParseFloat(string(v), 64)
		if err != nil {
			return err
		}
		*s.p = f
	case string:
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return err
		}
		*s.p = f
	default:
		return errConvert(src, "a float64")
	}
	return nil
}

type boolScanner struct{ p *bool }

func (s boolScanner) Scan(src any) error {
	switch v := src.(type) {
	case bool:
		*s.p = v
		return nil
	case int64:
		if v != 0 && v != 1 {
			return fmt.Errorf("data: %d is not a boolean", v)
		}
		*s.p = v == 1
		return nil
	case []byte:
		b, err := strconv.ParseBool(string(v))
		*s.p = b
		return err
	case string:
		b, err := strconv.ParseBool(v)
		*s.p = b
		return err
	}
	return errConvert(src, "a bool")
}

func scanString(p *string, src any) error {
	switch v := src.(type) {
	case string:
		*p = v
	case []byte:
		*p = string(v)
	case int64:
		*p = strconv.FormatInt(v, 10)
	case time.Time:
		*p = v.Format(time.RFC3339Nano)
	default:
		return errConvert(src, "a string")
	}
	return nil
}

func scanTime(p *time.Time, src any) error {
	t, ok := src.(time.Time)
	if !ok {
		return errConvert(src, "a time.Time")
	}
	*p = t.UTC()
	return nil
}

func scanUUID(p *uuid.UUID, src any) error {
	switch v := src.(type) {
	case string:
		return p.UnmarshalText([]byte(v))
	case []byte:
		if len(v) == len(p) {
			copy(p[:], v)
			return nil
		}
		return p.UnmarshalText(v)
	case [16]byte:
		*p = v
		return nil
	}
	return errConvert(src, "a uuid.UUID")
}

// funcScanner scans with a function.
type funcScanner[T any] struct {
	p    *T
	scan func(*T, any) error
}

func (s funcScanner[T]) Scan(src any) error { return s.scan(s.p, src) }

// nullable scans a NULL as a nil pointer, and a value into a new one.
type nullable[T any] struct {
	p    **T
	scan func(*T, any) error
}

func (s nullable[T]) Scan(src any) error {
	if src == nil {
		*s.p = nil
		return nil
	}
	v := new(T)
	if err := s.scan(v, src); err != nil {
		return err
	}
	*s.p = v
	return nil
}

func cmpErr(err, fallback error) error {
	if err != nil {
		return err
	}
	return fallback
}

// Rows is the result of [DB.Query]: sql.Rows whose Scan avoids reflection
// for the common destination types.
type Rows struct {
	*sql.Rows
}

// Scan copies the columns of the current row into dest.
func (r *Rows) Scan(dest ...any) error { return r.Rows.Scan(fast(dest)...) }

// RowOne is the result of [DB.QueryRow]: sql.Row whose Scan avoids
// reflection for the common destination types.
type RowOne struct {
	*sql.Row
}

// Scan copies the columns of the row into dest; it returns ErrNotFound
// when the query returned no row.
func (r *RowOne) Scan(dest ...any) error { return r.Row.Scan(fast(dest)...) }
