package config

import (
	"cmp"
	"encoding"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Bind fills a T from the keys under prefix ("" for the whole
// configuration) and returns it. Errors are recorded in c and reported by
// [Config.Err], so that wiring code stays short:
//
//	ds := config.Bind[DataSource](a.Config(), "datasource")
//
// Struct fields are named by the `cfg` tag, or by the field name in kebab
// case (MaxConns becomes max-conns); `cfg:"-"` skips a field and embedded
// structs without a tag are inlined. `default:"..."` gives a value used when
// the key is absent. `validate:"required"` makes an absent or empty key an
// error; it is the only rule supported for now.
//
// Supported types: strings, booleans, integers, floats, time.Duration,
// encoding.TextUnmarshaler, [Secret], pointers, structs, slices (a list, or
// a comma-separated string for scalar elements) and maps with string keys.
//
// Bind uses reflection; call it at startup only.
func Bind[T any](c *Config, prefix string) T {
	v, err := BindErr[T](c, prefix)
	if err != nil {
		c.mu.Lock()
		c.errs = append(c.errs, err)
		c.mu.Unlock()
	}
	return v
}

// BindErr is like [Bind] but returns the error instead of recording it.
func BindErr[T any](c *Config, prefix string) (T, error) {
	var v T
	path, err := splitKey(prefix)
	if err != nil {
		return v, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t := reflect.TypeFor[T]()
	if err := c.matchEnv(t, path); err != nil {
		return v, err
	}
	b := &binder{c: c}
	b.bind(reflect.ValueOf(&v).Elem(), path, fieldTags{})
	return v, errors.Join(b.errs...)
}

var (
	durationType        = reflect.TypeFor[time.Duration]()
	textUnmarshalerType = reflect.TypeFor[encoding.TextUnmarshaler]()
	secretTargetType    = reflect.TypeFor[secretTarget]()
)

// fieldTags are the tags of the struct field being bound.
type fieldTags struct {
	def      string
	hasDef   bool
	required bool
	secret   bool
}

// field describes a bindable struct field.
type field struct {
	index  int
	segs   []string // key segments; nil for an inlined embedded struct
	tags   fieldTags
	inline bool
}

// fields lists the bindable fields of struct type t.
func fields(t reflect.Type) ([]field, error) {
	var out []field
	for i := range t.NumField() {
		sf := t.Field(i)
		name, tagged := sf.Tag.Lookup("cfg")
		if name == "-" {
			continue
		}
		if sf.Anonymous && !tagged && sf.Type.Kind() == reflect.Struct {
			out = append(out, field{index: i, inline: true})
			continue
		}
		if !sf.IsExported() {
			continue
		}
		f := field{index: i}
		f.tags.def, f.tags.hasDef = sf.Tag.Lookup("default")
		for rule := range strings.SplitSeq(sf.Tag.Get("validate"), ",") {
			switch strings.TrimSpace(rule) {
			case "":
			case "required":
				f.tags.required = true
			default:
				return nil, fmt.Errorf("config: field %s.%s: unsupported validate rule %q (only required is supported)",
					t.Name(), sf.Name, rule)
			}
		}
		if name == "" {
			name = kebab(sf.Name)
		}
		segs, err := splitKey(name)
		if err != nil || segs == nil {
			return nil, fmt.Errorf("config: field %s.%s: invalid cfg tag %q", t.Name(), sf.Name, name)
		}
		f.segs = segs
		out = append(out, f)
	}
	return out, nil
}

// kebab converts a Go field name to kebab case: MaxConns → max-conns,
// HTTPPort → http-port, URL → url.
func kebab(name string) string {
	runes := []rune(name)
	var b strings.Builder
	for i, r := range runes {
		if unicode.IsUpper(r) {
			prevLower := i > 0 && !unicode.IsUpper(runes[i-1])
			nextLower := i > 0 && i+1 < len(runes) && unicode.IsLower(runes[i+1]) && unicode.IsUpper(runes[i-1])
			if prevLower || nextLower {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

type binder struct {
	c    *Config
	errs []error
}

// RequiredError reports a required key without a value. Inspection
// modes that check a configuration before deployment, such as tenon
// doctor, list these keys as values the deployment provides.
type RequiredError struct {
	// Key is the full key, such as datasource.url; Origin where the empty
	// value was set, or "config" when the key is not set at all.
	Key, Origin string
	// Empty is true when the key is set to an empty value.
	Empty bool
}

func (e *RequiredError) Error() string {
	if e.Empty {
		return e.Origin + ": " + e.Key + ": is required but empty"
	}
	return e.Origin + ": " + e.Key + ": is required"
}

func (b *binder) required(origin string, path []string, empty bool) {
	b.errs = append(b.errs, &RequiredError{Key: strings.Join(path, "."), Origin: cmp.Or(origin, "config"), Empty: empty})
}

func (b *binder) errorf(origin string, path []string, format string, args ...any) {
	key := strings.Join(path, ".")
	if key == "" {
		key = "(root)"
	}
	if origin == "" {
		origin = "config"
	}
	b.errs = append(b.errs, fmt.Errorf("%s: %s: %s", origin, key, fmt.Sprintf(format, args...)))
}

// children returns the direct children of path: canonical segment → segment
// as written, sorted by canonical segment.
func (b *binder) children(path []string) ([]string, map[string]string) {
	prefix := canonical(path)
	if prefix != "" {
		prefix += "."
	}
	depth := len(path)
	orig := make(map[string]string)
	for k, v := range b.c.tree {
		rest, ok := strings.CutPrefix(k, prefix)
		if !ok || rest == "" {
			continue
		}
		seg, _, _ := strings.Cut(rest, ".")
		if _, seen := orig[seg]; !seen {
			orig[seg] = v.path[depth]
		}
	}
	return sortedKeys(orig), orig
}

// present reports whether path or anything below it is set.
func (b *binder) present(path []string) bool {
	if _, ok := b.c.tree[canonical(path)]; ok {
		return true
	}
	keys, _ := b.children(path)
	return len(keys) > 0
}

// bind fills rv from path and reports whether any configuration value was
// found for it.
func (b *binder) bind(rv reflect.Value, path []string, tags fieldTags) bool {
	t := rv.Type()
	if isLeaf(t) {
		return b.scalar(rv, path, tags)
	}
	switch t.Kind() {
	case reflect.Pointer:
		if !b.present(path) && !tags.hasDef {
			return false
		}
		p := reflect.New(t.Elem())
		found := b.bind(p.Elem(), path, tags)
		rv.Set(p)
		return found
	case reflect.Struct:
		return b.structure(rv, path, tags)
	case reflect.Slice:
		return b.slice(rv, path, tags)
	case reflect.Map:
		return b.mapping(rv, path, tags)
	}
	b.errorf("", path, "unsupported type %s", t)
	return false
}

// isLeaf reports whether t is bound from a single string.
func isLeaf(t reflect.Type) bool {
	pt := reflect.PointerTo(t)
	if pt.Implements(secretTargetType) || pt.Implements(textUnmarshalerType) || t == durationType {
		return true
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64:
		return true
	case reflect.Slice:
		return t.Elem().Kind() == reflect.Uint8 // []byte
	}
	return false
}

// scalar binds a leaf from the value at path, or from its default.
func (b *binder) scalar(rv reflect.Value, path []string, tags fieldTags) bool {
	secret := tags.secret || reflect.PointerTo(rv.Type()).Implements(secretTargetType)
	k := canonical(path)
	v := b.c.tree[k]
	if v == nil {
		if keys, orig := b.children(path); len(keys) > 0 {
			child := b.c.tree[k+"."+keys[0]]
			if child == nil {
				child = &value{}
			}
			b.errorf(child.origin, path, "expected a single value, found %s below it", orig[keys[0]])
			return true
		}
		if tags.hasDef {
			s, err := b.c.expand(tags.def, nil)
			if err == nil {
				err = parseInto(rv, s)
			}
			if err != nil {
				b.errorf("default", path, "invalid default: %v", err)
			}
		}
		return false
	}
	v.used = true
	if secret {
		v.secret = true
	}
	if v.list {
		b.errorf(v.origin, path, "expected a single value, found a list")
		return true
	}
	s, err := b.c.expand(v.raw, nil)
	if err != nil {
		b.errorf(v.origin, path, "%v", err)
		return true
	}
	if tags.required && s == "" {
		b.required(v.origin, path, true)
		return true
	}
	if err := parseInto(rv, s); err != nil {
		shown := strconv.Quote(s)
		if secret || v.lenient {
			shown = mask
		}
		b.errorf(v.origin, path, "%s is not a valid %s", shown, typeLabel(rv.Type()))
	}
	return true
}

func typeLabel(t reflect.Type) string {
	if t == durationType {
		return "duration (such as 30s or 1m30s)"
	}
	if t.Kind() == reflect.Bool {
		return "bool (true or false)"
	}
	return t.String()
}

// parseInto converts s and stores it in the leaf rv.
func parseInto(rv reflect.Value, s string) error {
	t := rv.Type()
	if st, ok := rv.Addr().Interface().(secretTarget); ok {
		return parseInto(reflect.ValueOf(st.secretTarget()).Elem(), s)
	}
	if tu, ok := rv.Addr().Interface().(encoding.TextUnmarshaler); ok {
		return tu.UnmarshalText([]byte(s))
	}
	if t == durationType {
		d, err := time.ParseDuration(s)
		if err != nil {
			return err
		}
		rv.SetInt(int64(d))
		return nil
	}
	switch t.Kind() {
	case reflect.String:
		rv.SetString(s)
	case reflect.Bool:
		v, err := strconv.ParseBool(s)
		if err != nil {
			return err
		}
		rv.SetBool(v)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v, err := strconv.ParseInt(s, 10, t.Bits())
		if err != nil {
			return err
		}
		rv.SetInt(v)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		v, err := strconv.ParseUint(s, 10, t.Bits())
		if err != nil {
			return err
		}
		rv.SetUint(v)
	case reflect.Float32, reflect.Float64:
		v, err := strconv.ParseFloat(s, t.Bits())
		if err != nil {
			return err
		}
		rv.SetFloat(v)
	case reflect.Slice: // []byte
		rv.SetBytes([]byte(s))
	default:
		return fmt.Errorf("unsupported type %s", t)
	}
	return nil
}

func (b *binder) structure(rv reflect.Value, path []string, tags fieldTags) bool {
	found := false
	if v := b.c.tree[canonical(path)]; v != nil && path != nil {
		v.used = true
		if v.raw != "" || v.list {
			b.errorf(v.origin, path, "expected a mapping")
			return true
		}
		found = true
	}
	fs, err := fields(rv.Type())
	if err != nil {
		b.errs = append(b.errs, err)
		return found
	}
	for _, f := range fs {
		fv := rv.Field(f.index)
		if f.inline {
			found = b.structure(fv, path, fieldTags{secret: tags.secret}) || found
			continue
		}
		ft := f.tags
		ft.secret = ft.secret || tags.secret
		child := slices.Concat(path, f.segs)
		got := b.bind(fv, child, ft)
		if ft.required && !got && !ft.hasDef {
			b.required("", child, false)
		}
		found = found || got
	}
	return found
}

func (b *binder) slice(rv reflect.Value, path []string, tags fieldTags) bool {
	t := rv.Type()
	v := b.c.tree[canonical(path)]
	keys, orig := b.children(path)

	// A single value: a comma-separated list of scalars.
	if (v != nil && !v.list && len(keys) == 0) || (v == nil && len(keys) == 0 && tags.hasDef) {
		raw, origin := tags.def, "default"
		if v != nil {
			v.used = true
			raw, origin = v.raw, v.origin
		}
		if !isLeaf(t.Elem()) {
			b.errorf(origin, path, "expected a list")
			return v != nil
		}
		s, err := b.c.expand(raw, nil)
		if err != nil {
			b.errorf(origin, path, "%v", err)
			return v != nil
		}
		out := reflect.MakeSlice(t, 0, 0)
		if strings.TrimSpace(s) != "" {
			for part := range strings.SplitSeq(s, ",") {
				ev := reflect.New(t.Elem()).Elem()
				if err := parseInto(ev, strings.TrimSpace(part)); err != nil {
					b.errorf(origin, path, "item %q is not a valid %s", strings.TrimSpace(part), typeLabel(t.Elem()))
					return v != nil
				}
				out = reflect.Append(out, ev)
			}
		}
		rv.Set(out)
		return v != nil
	}
	if v == nil && len(keys) == 0 {
		return false
	}
	if v != nil {
		v.used = true
		if v.raw != "" {
			b.errorf(v.origin, path, "expected a list, found both a value and items below it")
			return true
		}
	}
	idx := make([]int, 0, len(keys))
	for _, k := range keys {
		i, err := strconv.Atoi(k)
		if err != nil || i < 0 || strconv.Itoa(i) != k {
			child := b.c.tree[canonical(path)+"."+k]
			origin := ""
			if child != nil {
				origin = child.origin
			}
			b.errorf(origin, path, "expected a list index, found %q", orig[k])
			return true
		}
		idx = append(idx, i)
	}
	slices.Sort(idx)
	for want, got := range idx {
		if want != got {
			b.errorf("", path, "list index %d is missing", want)
			return true
		}
	}
	out := reflect.MakeSlice(t, len(idx), len(idx))
	for i := range idx {
		b.bind(out.Index(i), slices.Concat(path, []string{strconv.Itoa(i)}), fieldTags{secret: tags.secret})
	}
	rv.Set(out)
	return true
}

func (b *binder) mapping(rv reflect.Value, path []string, tags fieldTags) bool {
	t := rv.Type()
	if t.Key().Kind() != reflect.String {
		b.errorf("", path, "unsupported map key type %s: use string keys", t.Key())
		return false
	}
	v := b.c.tree[canonical(path)]
	keys, orig := b.children(path)
	if v == nil && len(keys) == 0 {
		return false
	}
	if v != nil {
		v.used = true
		if v.raw != "" || v.list {
			b.errorf(v.origin, path, "expected a mapping")
			return true
		}
	}
	out := reflect.MakeMapWithSize(t, len(keys))
	for _, k := range keys {
		ev := reflect.New(t.Elem()).Elem()
		b.bind(ev, slices.Concat(path, []string{orig[k]}), fieldTags{secret: tags.secret})
		out.SetMapIndex(reflect.ValueOf(orig[k]).Convert(t.Key()), ev)
	}
	rv.Set(out)
	return true
}
