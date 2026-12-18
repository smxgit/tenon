package gen

import (
	"fmt"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// jsonObj is a JSON object under construction whose members keep their
// order: generated schemas read as they were written.
type jsonObj struct {
	keys []string
	vals []string // raw JSON
}

func (o *jsonObj) set(k, raw string) *jsonObj {
	if i := slices.Index(o.keys, k); i >= 0 {
		o.vals[i] = raw
		return o
	}
	o.keys, o.vals = append(o.keys, k), append(o.vals, raw)
	return o
}

func (o *jsonObj) String() string {
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.Quote(k) + ":" + o.vals[i])
	}
	b.WriteByte('}')
	return b.String()
}

// jsonString quotes s as a JSON string.
func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteString(`\` + string(r))
		case r < 0x20:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func ref(name string) string { return `{"$ref":"#/components/schemas/` + name + `"}` }

// schema returns the JSON Schema of t as encoding/json/v2 writes it. A
// named struct becomes a component, recorded in j.components; others are
// inline. What the generator leaves to encoding/json/v2 is {}.
func (j *jsonGen) schema(t types.Type) string {
	switch {
	case isNamed(t, "time", "Time"):
		return `{"type":"string","format":"date-time"}`
	case isNamed(t, "uuid", "UUID"):
		return `{"type":"string","format":"uuid"}`
	case unsupported(t) != "" || !j.nameable(t):
		return `{}`
	}
	switch marshalMethod(t) {
	case mText:
		return `{"type":"string"}`
	case mJSON, mJSONTo:
		return `{}`
	}
	switch u := types.Unalias(t).Underlying().(type) {
	case *types.Basic:
		return basicSchema(u)
	case *types.Pointer:
		return `{"anyOf":[` + j.schema(u.Elem()) + `,{"type":"null"}]}`
	case *types.Slice:
		if isByte(u.Elem()) {
			return `{"type":"string","contentEncoding":"base64"}`
		}
		return `{"type":"array","items":` + j.schema(u.Elem()) + `}`
	case *types.Array:
		if isByte(u.Elem()) {
			return `{"type":"string","contentEncoding":"base64"}`
		}
		return fmt.Sprintf(`{"type":"array","items":%s,"minItems":%d,"maxItems":%d}`, j.schema(u.Elem()), u.Len(), u.Len())
	case *types.Map:
		if j.keyName(u.Key()) == "" {
			return `{}`
		}
		o := (&jsonObj{}).set("type", `"object"`)
		if b, ok := u.Key().Underlying().(*types.Basic); ok && b.Info()&types.IsString == 0 {
			if b.Info()&types.IsUnsigned != 0 {
				o.set("propertyNames", `{"pattern":"^(0|[1-9][0-9]*)$"}`)
			} else {
				o.set("propertyNames", `{"pattern":"^-?(0|[1-9][0-9]*)$"}`)
			}
		}
		return o.set("additionalProperties", j.schema(u.Elem())).String()
	case *types.Struct:
		n, named := types.Unalias(t).(*types.Named)
		if !named {
			return j.structSchema(t, u)
		}
		name := j.suffix(n)
		if _, ok := j.components[name]; !ok {
			j.components[name] = "" // under construction: recursive types
			j.components[name] = j.structSchema(t, u)
		}
		return ref(name)
	}
	return `{}`
}

func basicSchema(b *types.Basic) string {
	bits := basicBits(b)
	if bits == 0 {
		bits = 64 // int, uint, uintptr
	}
	switch {
	case b.Info()&types.IsBoolean != 0:
		return `{"type":"boolean"}`
	case b.Info()&types.IsString != 0:
		return `{"type":"string"}`
	case b.Info()&types.IsUnsigned != 0:
		return fmt.Sprintf(`{"type":"integer","minimum":0,"maximum":%d}`, uint64(1)<<bits-1)
	case b.Info()&types.IsInteger != 0:
		if bits == 32 || bits == 64 {
			return fmt.Sprintf(`{"type":"integer","format":"int%d"}`, bits)
		}
		return fmt.Sprintf(`{"type":"integer","minimum":%d,"maximum":%d}`, -(int64(1) << (bits - 1)), int64(1)<<(bits-1)-1)
	case b.Info()&types.IsFloat != 0:
		if bits == 32 {
			return `{"type":"number","format":"float"}`
		}
		return `{"type":"number","format":"double"}`
	}
	return `{}`
}

// structSchema describes the members of a struct as encoding/json/v2
// writes them: those it always writes are required.
func (j *jsonGen) structSchema(t types.Type, st *types.Struct) string {
	// Tag errors are reported once, by the codecs.
	n := len(j.g.errs)
	fields := j.fields(j.goName(t), st, j.pos(t))
	j.g.errs = j.g.errs[:n]
	props := &jsonObj{}
	var required []string
	for _, f := range fields {
		props.set(f.name, j.schema(f.t))
		if !f.omitEmpt && !f.omitZero && !viaPointer(f.path) {
			required = append(required, jsonString(f.name))
		}
	}
	o := (&jsonObj{}).set("type", `"object"`).set("properties", props.String())
	if len(required) > 0 {
		o.set("required", "["+strings.Join(required, ",")+"]")
	}
	return o.String()
}

// viaPointer reports a member of an embedded pointer, absent when it is nil.
func viaPointer(path []step) bool {
	return slices.ContainsFunc(path[:len(path)-1], func(s step) bool { return s.ptr })
}

// components writes the schemas of the named types, sorted, as a map the
// registrations share; it returns "" when there are none.
func (j *jsonGen) writeComponents() string {
	if len(j.components) == 0 {
		return ""
	}
	names := make([]string, 0, len(j.components))
	for n := range j.components {
		names = append(names, n)
	}
	slices.Sort(names)
	j.printf("\n// tenonSchemas are the JSON Schemas of the named types above, for the\n// OpenAPI document.\nvar tenonSchemas = map[string]string{\n")
	for _, n := range names {
		j.printf("%q: %s,\n", n, goString(j.components[n]))
	}
	j.printf("}\n")
	return "tenonSchemas"
}

// goString is a Go literal of s: raw when it can be.
func goString(s string) string {
	if !strings.Contains(s, "`") {
		return "`" + s + "`"
	}
	return strconv.Quote(s)
}

// inputSchema returns the registration of what the generated Bind of the
// input type name reads, or "" when it reads nothing.
func (g *generator) inputSchema(name string, fields []field) string {
	var params []string
	body := &jsonObj{}
	var required []string
	bodyType := ""
	formType := "application/x-www-form-urlencoded"
	if slices.ContainsFunc(fields, func(f field) bool { return f.source == "file" }) {
		formType = "multipart/form-data"
	}
	for _, f := range fields {
		switch f.source {
		case "", "json", "form", "file":
			if f.source == "" {
				continue
			}
			t := "application/json"
			if f.source != "json" {
				t = formType
			}
			if bodyType != "" && bodyType != t {
				g.errorf(g.pkg.types[name].Pos(), "%s: reads both a JSON and a form body", name)
				return ""
			}
			bodyType = t
			pname := f.name
			if f.source == "json" {
				jn, _, _ := strings.Cut(f.jsonTag, ",")
				pname = cmpOr(jn, f.goName)
			}
			body.set(pname, g.fieldSchema(name, f))
			if f.required() {
				required = append(required, jsonString(pname))
			}
		default:
			req := ""
			if f.required() || f.source == "path" {
				req = " Required: true,"
			}
			params = append(params, fmt.Sprintf("{In: %q, Name: %q,%s Schema: %s}",
				f.source, f.name, req, goString(g.fieldSchema(name, f))))
		}
	}
	if len(params) == 0 && bodyType == "" {
		return ""
	}
	g.importPath(webPkg, "web")
	var b strings.Builder
	fmt.Fprintf(&b, "web.RegisterInput[%s](web.InputSchema{", name)
	if len(params) > 0 {
		fmt.Fprintf(&b, "Params: []web.Param{\n%s,\n}", strings.Join(params, ",\n"))
	}
	if bodyType != "" {
		if len(params) > 0 {
			b.WriteString(",\n")
		}
		o := (&jsonObj{}).set("type", `"object"`).set("properties", body.String())
		if len(required) > 0 {
			o.set("required", "["+strings.Join(required, ",")+"]")
		}
		fmt.Fprintf(&b, "BodyType: %q, BodyRequired: %t,\nBody: &web.Schema{JSON: %s, Components: tenonSchemas}",
			bodyType, len(required) > 0, goString(o.String()))
	}
	b.WriteString("})\n")
	return b.String()
}

func (f field) required() bool {
	return slices.ContainsFunc(f.rules, func(r rule) bool { return r.name == "required" })
}

// fieldSchema is the schema of an input field: its type, its default and
// its validate rules.
func (g *generator) fieldSchema(typeName string, f field) string {
	o := &jsonObj{}
	switch f.kind {
	case kString, kDuration, kText:
		o.set("type", `"string"`)
	case kBool:
		o.set("type", `"boolean"`)
	case kInt:
		o.set("type", `"integer"`)
	case kUint:
		o.set("type", `"integer"`).set("minimum", "0")
	case kFloat:
		o.set("type", `"number"`)
	case kUUID:
		o.set("type", `"string"`).set("format", `"uuid"`)
	case kStrings:
		o.set("type", `"array"`).set("items", `{"type":"string"}`)
	case kUpload:
		return `{"type":"string","format":"binary"}`
	case kUploads:
		return fmt.Sprintf(`{"type":"array","items":{"type":"string","format":"binary"},"maxItems":%d}`, f.maxFiles)
	default:
		// A JSON field of another type: its schema as a member.
		if g.json != nil {
			if obj := g.json.pkg.Scope().Lookup(typeName); obj != nil {
				if st, ok := obj.Type().Underlying().(*types.Struct); ok {
					for i := range st.NumFields() {
						if st.Field(i).Name() == f.goName {
							return g.json.schema(st.Field(i).Type())
						}
					}
				}
			}
		}
		return `{}`
	}
	if f.def != "" {
		switch f.kind {
		case kBool, kInt, kUint, kFloat:
			if _, err := strconv.ParseFloat(f.def, 64); err == nil || f.kind == kBool {
				o.set("default", f.def)
			}
		case kStrings:
		default:
			o.set("default", jsonString(f.def))
		}
	}
	length, items := "Length", "Items"
	for _, r := range f.rules {
		switch r.name {
		case "required":
			switch f.kind {
			case kString:
				o.set("minLength", "1")
			case kStrings:
				o.set("minItems", "1")
			}
		case "email":
			o.set("format", `"email"`)
		case "len", "min", "max":
			lo, hi := r.name == "len" || r.name == "min", r.name == "len" || r.name == "max"
			var prefix string
			switch f.kind {
			case kString:
				prefix = length
			case kStrings:
				prefix = items
			default:
				if lo {
					o.set("minimum", r.arg)
				}
				if hi {
					o.set("maximum", r.arg)
				}
				continue
			}
			if lo {
				o.set("min"+prefix, r.arg)
			}
			if hi {
				o.set("max"+prefix, r.arg)
			}
		case "oneof":
			var vals []string
			for s := range strings.FieldsSeq(r.arg) {
				if f.kind == kString || f.kind == kText {
					s = jsonString(s)
				}
				vals = append(vals, s)
			}
			o.set("enum", "["+strings.Join(vals, ",")+"]")
		}
	}
	return o.String()
}
