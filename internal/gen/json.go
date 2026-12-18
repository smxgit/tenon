package gen

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// JSON codecs. For every type a handler returns, and every type such a
// type reaches, the generator writes an encode and a decode function that
// follow the rules of encoding/json/v2 without reflection, and registers
// the handler types with web.RegisterJSON. Request bodies are decoded by
// the same functions from the generated Bind methods.

const (
	webPkg   = "github.com/smxgit/tenon/web"
	jobsPkg  = "github.com/smxgit/tenon/jobs"
	jsoncPkg = "github.com/smxgit/tenon/web/jsonc"
)

type jsonGen struct {
	g     *generator
	pkg   *types.Package
	info  *types.Info
	key   map[string]string // type key -> function suffix
	taken map[string]string // suffix -> type key
	queue []types.Type
	done  map[string]bool
	// reflective marks functions that fall back to encoding/json/v2, deps
	// the functions each one calls.
	reflective map[string]bool
	deps       map[string][]string
	roots      []types.Type
	components map[string]string // schemas of named struct types
	anon       int
	out        bytes.Buffer
}

func newJSONGen(g *generator, pkg *types.Package, info *types.Info) *jsonGen {
	return &jsonGen{g: g, pkg: pkg, info: info, key: map[string]string{}, taken: map[string]string{},
		done: map[string]bool{}, reflective: map[string]bool{}, deps: map[string][]string{},
		components: map[string]string{}}
}

func typeKey(t types.Type) string { return types.TypeString(t, nil) }

func (j *jsonGen) printf(format string, args ...any) { fmt.Fprintf(&j.out, format, args...) }

// qualifier names a package in the generated file, recording its import.
func (j *jsonGen) qualifier(p *types.Package) string {
	if p == j.pkg {
		return ""
	}
	return j.g.importPath(p.Path(), p.Name())
}

// goName names t in error messages, without recording imports.
func (j *jsonGen) goName(t types.Type) string {
	return strconv.Quote(types.TypeString(t, func(p *types.Package) string {
		if p == j.pkg {
			return ""
		}
		return p.Name()
	}))
}

// typeExpr is the Go source of t in the generated file.
func (j *jsonGen) typeExpr(t types.Type) string { return types.TypeString(t, j.qualifier) }

// nameable reports whether t can be written in the generated file: no
// unexported type of another package.
func (j *jsonGen) nameable(t types.Type) bool {
	switch t := types.Unalias(t).(type) {
	case *types.Basic:
		// An invalid type: a dependency without export data. The value
		// is left to encoding/json/v2 until the next generation.
		return t.Kind() != types.Invalid
	case *types.Named:
		if t.Obj().Pkg() != nil && t.Obj().Pkg() != j.pkg && !t.Obj().Exported() {
			return false
		}
		for i := range t.TypeArgs().Len() {
			if !j.nameable(t.TypeArgs().At(i)) {
				return false
			}
		}
		return true
	case *types.Pointer:
		return j.nameable(t.Elem())
	case *types.Slice:
		return j.nameable(t.Elem())
	case *types.Array:
		return j.nameable(t.Elem())
	case *types.Map:
		return j.nameable(t.Key()) && j.nameable(t.Elem())
	case *types.Struct:
		for i := range t.NumFields() {
			f := t.Field(i)
			if !f.Exported() && f.Pkg() != j.pkg || !j.nameable(f.Type()) {
				return false
			}
		}
		return true
	}
	return true
}

// suffix returns the name part of the functions of t, unique in the file.
func (j *jsonGen) suffix(t types.Type) string {
	k := typeKey(t)
	if s, ok := j.key[k]; ok {
		return s
	}
	base := j.describe(t)
	s := base
	for n := 2; j.taken[s] != ""; n++ {
		s = base + strconv.Itoa(n)
	}
	j.key[k], j.taken[s] = s, k
	return s
}

func (j *jsonGen) describe(t types.Type) string {
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		s := upperFirst(t.Obj().Name())
		if p := t.Obj().Pkg(); p != nil && p != j.pkg {
			s = upperFirst(p.Name()) + s
		}
		for i := range t.TypeArgs().Len() {
			s += j.describe(t.TypeArgs().At(i))
		}
		return s
	case *types.Basic:
		return upperFirst(t.Name())
	case *types.Pointer:
		return "Ptr" + j.describe(t.Elem())
	case *types.Slice:
		return "Slice" + j.describe(t.Elem())
	case *types.Array:
		return fmt.Sprintf("Array%d%s", t.Len(), j.describe(t.Elem()))
	case *types.Map:
		return "Map" + j.describe(t.Key()) + j.describe(t.Elem())
	case *types.Struct:
		j.anon++
		return fmt.Sprintf("Struct%d", j.anon)
	}
	return "Value"
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// fn returns the suffix of the functions of a composite type, queuing their
// generation, and records the dependency of the function from.
func (j *jsonGen) fn(from string, t types.Type) string {
	s := j.suffix(t)
	if !j.done[s] {
		j.done[s] = true
		j.queue = append(j.queue, t)
	}
	if from != "" {
		j.deps[from] = append(j.deps[from], s)
	}
	return s
}

// method kinds a type may implement, by priority, as encoding/json/v2.
const (
	mNone = iota
	mJSONTo
	mJSON
	mText
)

func hasMethod(t types.Type, name string, params, results int) bool {
	ms := types.NewMethodSet(types.NewPointer(t))
	sel := ms.Lookup(nil, name)
	if sel == nil {
		// Unexported packages: look the method up by name in any package.
		for i := range ms.Len() {
			if ms.At(i).Obj().Name() == name {
				sel = ms.At(i)
				break
			}
		}
	}
	if sel == nil {
		return false
	}
	sig, ok := sel.Type().(*types.Signature)
	return ok && sig.Params().Len() == params && sig.Results().Len() == results
}

func marshalMethod(t types.Type) int {
	if _, ok := types.Unalias(t).(*types.Pointer); ok {
		return mNone
	}
	switch {
	case hasMethod(t, "MarshalJSONTo", 1, 1):
		return mJSONTo
	case hasMethod(t, "MarshalJSON", 0, 2):
		return mJSON
	case hasMethod(t, "MarshalText", 0, 2):
		return mText
	}
	return mNone
}

func unmarshalMethod(t types.Type) int {
	if _, ok := types.Unalias(t).(*types.Pointer); ok {
		return mNone
	}
	switch {
	case hasMethod(t, "UnmarshalJSONFrom", 1, 1):
		return mJSONTo
	case hasMethod(t, "UnmarshalJSON", 1, 1):
		return mJSON
	case hasMethod(t, "UnmarshalText", 1, 1):
		return mText
	}
	return mNone
}

func isNamed(t types.Type, path, name string) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path && n.Obj().Name() == name
}

// unsupported reports a type encoding/json/v2 refuses, or that the
// generator does not handle.
func unsupported(t types.Type) string {
	if isNamed(t, "time", "Duration") {
		return "time.Duration has no default JSON representation in encoding/json/v2: use a string or a number"
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsComplex != 0:
			return "complex numbers have no JSON representation"
		case u.Kind() == types.UnsafePointer:
			return "unsafe.Pointer has no JSON representation"
		}
	case *types.Chan, *types.Signature:
		return t.String() + " has no JSON representation"
	}
	return ""
}

func isByte(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.Byte && marshalMethod(t) == mNone && unmarshalMethod(t) == mNone
}

// check ends an if statement that tests err: "if err := f(); " + check,
// or "if " + check after a statement that sets err.
const check = "err != nil {\nreturn err\n}\n"

// encode returns statements that write src, an addressable expression of
// type t; from is the function they belong to.
func (j *jsonGen) encode(from, src string, t types.Type, pos token.Pos) string {
	if msg := unsupported(t); msg != "" {
		j.g.errorf(pos, "%s", msg)
		return ""
	}
	if !j.nameable(t) {
		j.reflective[from] = true
		return fmt.Sprintf("if err := json.MarshalEncode(enc, &%s); %s", src, check)
	}
	if isNamed(t, "time", "Time") {
		return fmt.Sprintf("if err := jsonc.WriteTime(enc, %s); %s", src, check)
	}
	switch marshalMethod(t) {
	case mJSONTo:
		return fmt.Sprintf("if err := %s.MarshalJSONTo(enc); %s", src, check)
	case mJSON:
		return fmt.Sprintf("if err := jsonc.WriteJSON(enc, &%s); %s", src, check)
	case mText:
		return fmt.Sprintf("if err := jsonc.WriteText(enc, &%s); %s", src, check)
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		var tok string
		switch {
		case u.Info()&types.IsBoolean != 0:
			tok = fmt.Sprintf("jsontext.Bool(bool(%s))", src)
		case u.Info()&types.IsString != 0:
			tok = fmt.Sprintf("jsontext.String(string(%s))", src)
		case u.Info()&types.IsUnsigned != 0:
			tok = fmt.Sprintf("jsontext.Uint(uint64(%s))", src)
		case u.Info()&types.IsInteger != 0:
			tok = fmt.Sprintf("jsontext.Int(int64(%s))", src)
		case u.Kind() == types.Float32:
			return fmt.Sprintf("if err := jsonc.WriteFloat(enc, float64(%s), 32); %s", src, check)
		case u.Info()&types.IsFloat != 0:
			return fmt.Sprintf("if err := jsonc.WriteFloat(enc, float64(%s), 64); %s", src, check)
		}
		return fmt.Sprintf("if err := enc.WriteToken(%s); %s", tok, check)
	case *types.Pointer:
		return fmt.Sprintf("if %s == nil {\nif err := enc.WriteToken(jsontext.Null); %s} else {\n%s}\n",
			src, check, j.encode(from, "(*"+src+")", u.Elem(), pos))
	case *types.Interface:
		j.reflective[from] = true
		return fmt.Sprintf("if err := json.MarshalEncode(enc, &%s); %s", src, check)
	}
	return fmt.Sprintf("if err := tenonEncode%s(enc, &%s); %s", j.fn(from, t), src, check)
}

// decode returns statements that read into dst, an addressable expression
// of type t.
func (j *jsonGen) decode(from, dst string, t types.Type, pos token.Pos) string {
	if msg := unsupported(t); msg != "" {
		j.g.errorf(pos, "%s", msg)
		return ""
	}
	if !j.nameable(t) {
		j.reflective[from] = true
		return fmt.Sprintf("if err := json.UnmarshalDecode(dec, &%s); %s", dst, check)
	}
	goType := j.goName(t)
	if isNamed(t, "time", "Time") {
		return j.orNull(dst, t, fmt.Sprintf("x, err := jsonc.ReadTime(dec)\nif %s%s = x\n", check, dst))
	}
	switch unmarshalMethod(t) {
	case mJSONTo:
		return fmt.Sprintf("if err := %s.UnmarshalJSONFrom(dec); %s", dst, check)
	case mJSON:
		return fmt.Sprintf("if err := jsonc.ReadJSON(dec, &%s); %s", dst, check)
	case mText:
		return j.orNull(dst, t, fmt.Sprintf("if err := jsonc.ReadText(dec, &%s, %s); %s", dst, goType, check))
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		var read string
		switch {
		case u.Info()&types.IsBoolean != 0:
			read = "jsonc.ReadBool(dec)"
		case u.Info()&types.IsString != 0:
			read = fmt.Sprintf("jsonc.ReadString(dec, %s)", goType)
		case u.Info()&types.IsUnsigned != 0:
			read = fmt.Sprintf("jsonc.ReadUint(dec, %d, %s)", basicBits(u), goType)
		case u.Info()&types.IsInteger != 0:
			read = fmt.Sprintf("jsonc.ReadInt(dec, %d, %s)", basicBits(u), goType)
		case u.Info()&types.IsFloat != 0:
			read = fmt.Sprintf("jsonc.ReadFloat(dec, %d, %s)", basicBits(u), goType)
		}
		return j.orNull(dst, t, fmt.Sprintf("x, err := %s\nif %s%s = %s(x)\n", read, check, dst, j.typeExpr(t)))
	case *types.Pointer:
		return j.orNull(dst, t, fmt.Sprintf("if %s == nil {\n%s = new(%s)\n}\n%s", dst, dst, j.typeExpr(u.Elem()),
			j.decode(from, "(*"+dst+")", u.Elem(), pos)))
	case *types.Interface:
		j.reflective[from] = true
		return fmt.Sprintf("if err := json.UnmarshalDecode(dec, &%s); %s", dst, check)
	}
	return fmt.Sprintf("if err := tenonDecode%s(dec, &%s); %s", j.fn(from, t), dst, check)
}

// orNull wraps read so that a JSON null sets dst to its zero value, as
// encoding/json/v2 does.
func (j *jsonGen) orNull(dst string, t types.Type, read string) string {
	return fmt.Sprintf("if null, err := jsonc.Null(dec); err != nil {\nreturn err\n} else if null {\n%s = %s\n} else {\n%s}\n",
		dst, j.zero(t), read)
}

// zero is the zero value of t as an expression.
func (j *jsonGen) zero(t types.Type) string {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return "false"
		case u.Info()&types.IsString != 0:
			return `""`
		case u.Info()&types.IsNumeric != 0:
			return "0"
		}
	case *types.Pointer, *types.Slice, *types.Map, *types.Interface:
		return "nil"
	}
	return j.typeExpr(t) + "{}"
}

func basicBits(b *types.Basic) int {
	switch b.Kind() {
	case types.Int8, types.Uint8:
		return 8
	case types.Int16, types.Uint16:
		return 16
	case types.Int32, types.Uint32, types.Float32:
		return 32
	case types.Int64, types.Uint64, types.Float64:
		return 64
	}
	return 0 // int, uint, uintptr: the platform size
}

// jfield is a JSON member of a struct, possibly promoted from embedded
// structs.
type jfield struct {
	name     string
	path     []step
	t        types.Type
	depth    int
	tagged   bool
	omitZero bool
	omitEmpt bool
	pos      token.Pos
}

// step is one field selection on the way to a member; ptr marks an
// embedded pointer, elem its element type.
type step struct {
	name string
	ptr  bool
	elem types.Type
}

// fields lists the members of st by the rules of encoding/json/v2:
// exported fields, renamed by their json tag, embedded structs inlined,
// the shallowest member winning a name, a tagged one breaking a tie.
func (j *jsonGen) fields(owner string, st *types.Struct, pos token.Pos) []jfield {
	var all []jfield
	var walk func(st *types.Struct, path []step, depth int, seen map[string]bool)
	walk = func(st *types.Struct, path []step, depth int, seen map[string]bool) {
		for i := range st.NumFields() {
			f := st.Field(i)
			tag, hasTag := reflect.StructTag(st.Tag(i)).Lookup("json")
			if tag == "-" {
				continue
			}
			if strings.HasSuffix(tag, ",") {
				j.g.errorf(f.Pos(), "%s.%s: malformed json tag %q: trailing comma", owner, f.Name(), tag)
				continue
			}
			name, opts, _ := strings.Cut(tag, ",")
			jf := jfield{name: name, t: f.Type(), depth: depth, tagged: hasTag && name != "", pos: f.Pos()}
			for o := range strings.SplitSeq(opts, ",") {
				switch o {
				case "":
				case "omitzero":
					jf.omitZero = true
				case "omitempty":
					jf.omitEmpt = true
				default:
					j.g.errorf(f.Pos(), "%s.%s: json option %q is not supported by tenon generate", owner, f.Name(), o)
				}
			}
			if strings.HasPrefix(name, "'") {
				j.g.errorf(f.Pos(), "%s.%s: quoted json names are not supported by tenon generate", owner, f.Name())
				continue
			}
			if f.Embedded() && name == "" {
				et, ptr := f.Type(), false
				if p, ok := types.Unalias(et).(*types.Pointer); ok {
					et, ptr = p.Elem(), true
				}
				if inner, ok := et.Underlying().(*types.Struct); ok && marshalMethod(et) == mNone && unmarshalMethod(et) == mNone {
					k := typeKey(et)
					if seen[k] {
						continue
					}
					seen2 := maps(seen)
					seen2[k] = true
					walk(inner, append(slices.Clone(path), step{name: f.Name(), ptr: ptr, elem: et}), depth+1, seen2)
					continue
				}
			}
			if !f.Exported() {
				continue
			}
			if jf.name == "" {
				jf.name = f.Name()
			}
			jf.path = append(slices.Clone(path), step{name: f.Name()})
			all = append(all, jf)
		}
	}
	walk(st, nil, 0, map[string]bool{})
	// Resolve names.
	byName := map[string][]jfield{}
	var order []string
	for _, f := range all {
		if _, ok := byName[f.name]; !ok {
			order = append(order, f.name)
		}
		byName[f.name] = append(byName[f.name], f)
	}
	var out []jfield
	for _, n := range order {
		cands := byName[n]
		minDepth := slices.MinFunc(cands, func(a, b jfield) int { return a.depth - b.depth }).depth
		var top, tagged []jfield
		for _, c := range cands {
			if c.depth == minDepth {
				top = append(top, c)
				if c.tagged {
					tagged = append(tagged, c)
				}
			}
		}
		switch {
		case len(top) == 1:
			out = append(out, top[0])
		case len(tagged) == 1:
			out = append(out, tagged[0])
		default:
			j.g.errorf(pos, "%s: several fields have the JSON name %q at the same depth; rename one", owner, n)
		}
	}
	return out
}

func maps(m map[string]bool) map[string]bool {
	c := make(map[string]bool, len(m)+1)
	for k, v := range m {
		c[k] = v
	}
	return c
}

// selector is the expression of a member from v.
func selector(base string, path []step) string {
	s := base
	for _, st := range path {
		s += "." + st.name
	}
	return s
}

// zeroCond is a condition true when expr, of type t, is its zero value.
func (j *jsonGen) zeroCond(expr string, t types.Type, pos token.Pos) string {
	if hasMethod(t, "IsZero", 0, 1) {
		return expr + ".IsZero()"
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return fmt.Sprintf("%s == %s", expr, j.zero(t))
	case *types.Pointer, *types.Slice, *types.Map, *types.Interface:
		return expr + " == nil"
	case *types.Struct:
		if types.Comparable(t) && j.nameable(t) {
			return fmt.Sprintf("%s == (%s{})", expr, j.typeExpr(t))
		}
		var conds []string
		for i := range u.NumFields() {
			f := u.Field(i)
			if f.Name() == "_" {
				continue
			}
			if !f.Exported() && f.Pkg() != j.pkg {
				j.g.errorf(pos, "omitzero on %s: unexported fields of another package", t)
				return "false"
			}
			conds = append(conds, "("+j.zeroCond(expr+"."+f.Name(), f.Type(), pos)+")")
		}
		if len(conds) == 0 {
			return "true"
		}
		return strings.Join(conds, " && ")
	case *types.Array:
		if types.Comparable(t) {
			return fmt.Sprintf("%s == (%s{})", expr, j.typeExpr(t))
		}
	}
	j.g.errorf(pos, "omitzero on %s is not supported by tenon generate", t)
	return "false"
}

// emptyCond is a condition true when expr, of type t, encodes as null,
// "", {} or [], the members omitempty leaves out.
func (j *jsonGen) emptyCond(expr string, t types.Type, pos token.Pos) string {
	if marshalMethod(t) != mNone {
		j.g.errorf(pos, "omitempty on %s, which has its own JSON or text encoding: use omitzero", t)
		return "false"
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			return "len(" + expr + ") == 0"
		}
		return "false"
	case *types.Slice, *types.Map:
		return "len(" + expr + ") == 0"
	case *types.Array:
		if u.Len() == 0 {
			return "true"
		}
		return "false"
	case *types.Pointer:
		inner := j.emptyCond("(*"+expr+")", u.Elem(), pos)
		if inner == "false" {
			return expr + " == nil"
		}
		return fmt.Sprintf("%s == nil || %s", expr, inner)
	case *types.Interface:
		return expr + " == nil"
	}
	return "false"
}

// emit writes the encode and decode functions of every queued type.
func (j *jsonGen) emit() {
	for len(j.queue) > 0 {
		t := j.queue[0]
		j.queue = j.queue[1:]
		s := j.suffix(t)
		texpr := j.typeExpr(t)
		j.printf("\n// tenonEncode%s writes %s as encoding/json/v2 does.\n", s, texpr)
		j.printf("func tenonEncode%s(enc *jsontext.Encoder, v *%s) error {\n", s, texpr)
		j.printf("%s}\n", j.encodeBody(s, t))
		j.printf("\n// tenonDecode%s reads %s as encoding/json/v2 does.\n", s, texpr)
		j.printf("func tenonDecode%s(dec *jsontext.Decoder, v *%s) error {\n", s, texpr)
		j.printf("%s}\n", j.decodeBody(s, t))
	}
}

func (j *jsonGen) pos(t types.Type) token.Pos {
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return n.Obj().Pos()
	}
	return token.NoPos
}

func (j *jsonGen) encodeBody(s string, t types.Type) string {
	pos := j.pos(t)
	var b strings.Builder
	switch u := t.Underlying().(type) {
	case *types.Slice:
		if isByte(u.Elem()) {
			return "return jsonc.WriteBytes(enc, []byte(*v))\n"
		}
		fmt.Fprintf(&b, "if err := enc.WriteToken(jsontext.BeginArray); %s", check)
		fmt.Fprintf(&b, "for i := range *v {\n%s}\n", j.encode(s, "(*v)[i]", u.Elem(), pos))
		b.WriteString("return enc.WriteToken(jsontext.EndArray)\n")
	case *types.Array:
		if isByte(u.Elem()) {
			return "return jsonc.WriteBytes(enc, v[:])\n"
		}
		fmt.Fprintf(&b, "if err := enc.WriteToken(jsontext.BeginArray); %s", check)
		fmt.Fprintf(&b, "for i := range v {\n%s}\n", j.encode(s, "v[i]", u.Elem(), pos))
		b.WriteString("return enc.WriteToken(jsontext.EndArray)\n")
	case *types.Map:
		name := j.keyName(u.Key())
		if name == "" {
			j.reflective[s] = true
			return "return json.MarshalEncode(enc, v)\n"
		}
		j.g.importPath("slices", "slices")
		j.g.importPath("strings", "strings")
		fmt.Fprintf(&b, "if err := enc.WriteToken(jsontext.BeginObject); %s", check)
		fmt.Fprintf(&b, "member := func(name string, e %s) error {\n", j.typeExpr(u.Elem()))
		fmt.Fprintf(&b, "if err := enc.WriteToken(jsontext.String(name)); %s", check)
		fmt.Fprintf(&b, "%sreturn nil\n}\n", j.encode(s, "e", u.Elem(), pos))
		b.WriteString("if jsonc.Sorted(enc) {\n")
		fmt.Fprintf(&b, "type kv struct {\nname string\ne %s\n}\n", j.typeExpr(u.Elem()))
		b.WriteString("all := make([]kv, 0, len(*v))\n")
		fmt.Fprintf(&b, "for k, e := range *v {\nall = append(all, kv{%s, e})\n}\n", fmt.Sprintf(name, "k"))
		b.WriteString("slices.SortFunc(all, func(a, b kv) int { return strings.Compare(a.name, b.name) })\n")
		fmt.Fprintf(&b, "for _, m := range all {\nif err := member(m.name, m.e); %s}\n", check)
		b.WriteString("} else {\n")
		fmt.Fprintf(&b, "for k, e := range *v {\nif err := member(%s, e); %s}\n", fmt.Sprintf(name, "k"), check)
		b.WriteString("}\nreturn enc.WriteToken(jsontext.EndObject)\n")
	case *types.Struct:
		fmt.Fprintf(&b, "if err := enc.WriteToken(jsontext.BeginObject); %s", check)
		for _, f := range j.fields(j.goName(t), u, pos) {
			b.WriteString(j.encodeMember(s, f))
		}
		b.WriteString("return enc.WriteToken(jsontext.EndObject)\n")
	default:
		fmt.Fprintf(&b, "%sreturn nil\n", j.encode(s, "(*v)", t, pos))
	}
	return b.String()
}

// keyName returns a format, with %s for the key, that gives a map key's
// JSON name, or "" for key types left to encoding/json/v2.
func (j *jsonGen) keyName(k types.Type) string {
	if marshalMethod(k) != mNone || unmarshalMethod(k) != mNone {
		return ""
	}
	b, ok := k.Underlying().(*types.Basic)
	if !ok {
		return ""
	}
	switch {
	case b.Info()&types.IsString != 0:
		return "string(%s)"
	case b.Info()&types.IsUnsigned != 0:
		j.g.importPath("strconv", "strconv")
		return "strconv.FormatUint(uint64(%s), 10)"
	case b.Info()&types.IsInteger != 0:
		j.g.importPath("strconv", "strconv")
		return "strconv.FormatInt(int64(%s), 10)"
	}
	return ""
}

// encodeMember writes one struct member, skipping nil embedded pointers
// and omitted values.
func (j *jsonGen) encodeMember(s string, f jfield) string {
	var b strings.Builder
	closes := 0
	for i, st := range f.path[:len(f.path)-1] {
		if st.ptr {
			fmt.Fprintf(&b, "if %s != nil {\n", selector("v", f.path[:i+1]))
			closes++
		}
	}
	expr := selector("v", f.path)
	var conds []string
	if f.omitZero {
		conds = append(conds, j.zeroCond(expr, f.t, f.pos))
	}
	if f.omitEmpt {
		conds = append(conds, j.emptyCond(expr, f.t, f.pos))
	}
	if len(conds) > 0 {
		fmt.Fprintf(&b, "if !(%s) {\n", strings.Join(conds, " || "))
		closes++
	}
	fmt.Fprintf(&b, "if err := enc.WriteToken(jsontext.String(%q)); %s", f.name, check)
	b.WriteString(j.encode(s, expr, f.t, f.pos))
	b.WriteString(strings.Repeat("}\n", closes))
	return b.String()
}

func (j *jsonGen) decodeBody(s string, t types.Type) string {
	pos := j.pos(t)
	goType := j.goName(t)
	var b strings.Builder
	switch u := t.Underlying().(type) {
	case *types.Slice:
		fmt.Fprintf(&b, "if null, err := jsonc.Null(dec); err != nil {\nreturn err\n} else if null {\n*v = nil\nreturn nil\n}\n")
		if isByte(u.Elem()) {
			fmt.Fprintf(&b, "x, err := jsonc.ReadBytes(dec, %s)\nif %s*v = %s(x)\nreturn nil\n", goType, check, j.typeExpr(t))
			return b.String()
		}
		fmt.Fprintf(&b, "if _, err := jsonc.BeginArray(dec, %s); %s", goType, check)
		fmt.Fprintf(&b, "s := (*v)[:0]\nif s == nil {\ns = %s{}\n}\n", j.typeExpr(t))
		fmt.Fprintf(&b, "for {\nmore, err := jsonc.More(dec)\nif %sif !more {\nbreak\n}\n", check)
		fmt.Fprintf(&b, "var e %s\n%ss = append(s, e)\n}\n*v = s\nreturn nil\n", j.typeExpr(u.Elem()), j.decode(s, "e", u.Elem(), pos))
	case *types.Array:
		fmt.Fprintf(&b, "if null, err := jsonc.Null(dec); err != nil {\nreturn err\n} else if null {\n*v = %s{}\nreturn nil\n}\n", j.typeExpr(t))
		if isByte(u.Elem()) {
			fmt.Fprintf(&b, "x, err := jsonc.ReadBytes(dec, %s)\nif %s", goType, check)
			fmt.Fprintf(&b, "if len(x) != len(v) {\nreturn &jsonc.Error{Kind: '\"', GoType: %s, Err: errors.New(\"wrong length\")}\n}\ncopy(v[:], x)\nreturn nil\n", goType)
			j.g.importPath("errors", "errors")
			return b.String()
		}
		j.g.importPath("errors", "errors")
		fmt.Fprintf(&b, "if _, err := jsonc.BeginArray(dec, %s); %s", goType, check)
		b.WriteString("i := 0\nfor ; ; i++ {\nmore, err := jsonc.More(dec)\nif " + check + "if !more {\nbreak\n}\n")
		fmt.Fprintf(&b, "if i >= len(v) {\nreturn &jsonc.Error{Kind: '[', GoType: %s, Err: errors.New(\"too many array elements\")}\n}\n", goType)
		fmt.Fprintf(&b, "%s}\n", j.decode(s, "v[i]", u.Elem(), pos))
		fmt.Fprintf(&b, "if i < len(v) {\nreturn &jsonc.Error{Kind: '[', GoType: %s, Err: errors.New(\"too few array elements\")}\n}\nreturn nil\n", goType)
	case *types.Map:
		name := j.keyName(u.Key())
		if name == "" {
			j.reflective[s] = true
			return "return json.UnmarshalDecode(dec, v)\n"
		}
		fmt.Fprintf(&b, "if null, err := jsonc.Null(dec); err != nil {\nreturn err\n} else if null {\n*v = nil\nreturn nil\n}\n")
		fmt.Fprintf(&b, "if _, err := jsonc.BeginObject(dec, %s); %s", goType, check)
		fmt.Fprintf(&b, "if *v == nil {\n*v = %s{}\n}\n", j.typeExpr(t))
		fmt.Fprintf(&b, "for {\nmore, err := jsonc.More(dec)\nif %sif !more {\nbreak\n}\n", check)
		fmt.Fprintf(&b, "name, err := jsonc.Name(dec)\nif %s", check)
		b.WriteString(j.parseKey(u.Key(), goType))
		fmt.Fprintf(&b, "var e %s\n%s(*v)[k] = e\n}\nreturn nil\n", j.typeExpr(u.Elem()), j.decode(s, "e", u.Elem(), pos))
	case *types.Struct:
		fmt.Fprintf(&b, "if null, err := jsonc.Null(dec); err != nil {\nreturn err\n} else if null {\n*v = %s{}\nreturn nil\n}\n", j.typeExpr(t))
		fmt.Fprintf(&b, "if _, err := jsonc.BeginObject(dec, %s); %s", goType, check)
		b.WriteString(j.decodeMembers(s, "v", j.fields(j.goName(t), u, pos), goType))
	default:
		fmt.Fprintf(&b, "%sreturn nil\n", j.decode(s, "(*v)", t, pos))
	}
	return b.String()
}

// parseKey sets k, the map key, from name.
func (j *jsonGen) parseKey(k types.Type, goType string) string {
	b := k.Underlying().(*types.Basic)
	switch {
	case b.Info()&types.IsString != 0:
		return fmt.Sprintf("k := %s(name)\n", j.typeExpr(k))
	case b.Info()&types.IsUnsigned != 0:
		return fmt.Sprintf("n, err := jsonc.ParseUint(name, %d)\nif err != nil {\nreturn &jsonc.Error{Kind: '\"', GoType: %s, Err: err}\n}\nk := %s(n)\n",
			basicBits(b), goType, j.typeExpr(k))
	default:
		return fmt.Sprintf("n, err := jsonc.ParseInt(name, %d)\nif err != nil {\nreturn &jsonc.Error{Kind: '\"', GoType: %s, Err: err}\n}\nk := %s(n)\n",
			basicBits(b), goType, j.typeExpr(k))
	}
}

// decodeMembers reads the members of an object into base's fields: an
// unknown name is refused or skipped as jsonc.Unknown decides.
func (j *jsonGen) decodeMembers(s, base string, fields []jfield, goType string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "for {\nmore, err := jsonc.More(dec)\nif %sif !more {\nreturn nil\n}\n", check)
	fmt.Fprintf(&b, "name, err := jsonc.Name(dec)\nif %sswitch name {\n", check)
	for _, f := range fields {
		fmt.Fprintf(&b, "case %q:\n", f.name)
		for i, st := range f.path[:len(f.path)-1] {
			if st.ptr {
				sel := selector(base, f.path[:i+1])
				fmt.Fprintf(&b, "if %s == nil {\n%s = new(%s)\n}\n", sel, sel, j.typeExpr(st.elem))
			}
		}
		b.WriteString(j.decode(s, selector(base, f.path), f.t, f.pos))
	}
	fmt.Fprintf(&b, "default:\nif err := jsonc.Unknown(dec, name, %s); %s}\n}\n", goType, check)
	return b.String()
}

// bodyDecoder writes the function that reads the json-tagged fields of
// the input type name from a request body, and returns its name.
func (j *jsonGen) bodyDecoder(name string, body []field) string {
	obj := j.pkg.Scope().Lookup(name)
	if obj == nil {
		return ""
	}
	st, ok := obj.Type().Underlying().(*types.Struct)
	if !ok {
		return ""
	}
	byGo := map[string]*types.Var{}
	for i := range st.NumFields() {
		byGo[st.Field(i).Name()] = st.Field(i)
	}
	var fields []jfield
	for _, f := range body {
		v := byGo[f.goName]
		if v == nil {
			continue
		}
		jn, opts, _ := strings.Cut(f.jsonTag, ",")
		for o := range strings.SplitSeq(opts, ",") {
			if o != "" && o != "omitempty" && o != "omitzero" {
				j.g.errorf(v.Pos(), "%s.%s: json option %q is not supported by tenon generate", name, f.goName, o)
			}
		}
		fields = append(fields, jfield{name: cmpOr(jn, f.goName), path: []step{{name: f.goName}}, t: v.Type(), pos: v.Pos()})
	}
	s := "Body" + upperFirst(name)
	fn := "tenonDecode" + s
	goType := strconv.Quote(name)
	j.printf("\n// %s reads the JSON body of %s.\n", fn, name)
	j.printf("func %s(dec *jsontext.Decoder, in *%s) error {\n", fn, name)
	j.printf("if _, err := jsonc.BeginObject(dec, %s); %s", goType, check)
	j.printf("%s}\n", j.decodeMembers(s, "in", fields, goType))
	return fn
}

// handlers finds the functions shaped func(context.Context, In) (Out,
// error) and records their JSON outputs as roots.
func (j *jsonGen) handlers(files []*ast.File) {
	seen := map[string]bool{}
	add := func(sig *types.Signature) {
		if sig == nil || sig.Params().Len() != 2 || sig.Results().Len() != 2 {
			return
		}
		// A handler input is a struct with a Bind method, or one of this
		// package, whose Bind tenon generate writes: methods such as
		// Account(ctx, login string) or Save(ctx, security.Passkey) are
		// not handlers.
		in := sig.Params().At(1).Type()
		if _, ok := in.Underlying().(*types.Struct); !ok {
			return
		}
		if obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(in), true, nil, "Bind"); obj == nil {
			n, ok := types.Unalias(in).(*types.Named)
			if !ok || n.Obj().Pkg() != j.pkg {
				return
			}
		}
		if !isNamed(sig.Params().At(0).Type(), "context", "Context") ||
			!types.Identical(sig.Results().At(1).Type(), types.Universe.Lookup("error").Type()) {
			return
		}
		out := sig.Results().At(0).Type()
		if n, ok := types.Unalias(out).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == webPkg {
			switch n.Obj().Name() {
			case "NoContent":
				return
			case "Created":
				out = n.TypeArgs().At(0)
			}
		}
		if obj, _, _ := types.LookupFieldOrMethod(out, true, nil, "Render"); obj != nil {
			return // a view
		}
		if _, ok := types.Unalias(out).(*types.Interface); ok {
			return
		}
		if b, ok := out.(*types.Basic); ok && (b.Kind() == types.String || b.Kind() == types.Bool ||
			b.Kind() == types.Int || b.Kind() == types.Int64) {
			return // registered by web
		}
		if !j.nameable(out) || unsupported(out) != "" {
			return
		}
		if k := typeKey(out); !seen[k] {
			seen[k] = true
			j.roots = append(j.roots, out)
		}
	}
	// The arguments of jobs.Define are encoded when a job is enqueued,
	// inside requests.
	addArgs := func(call *ast.CallExpr) {
		var id *ast.Ident
		switch fn := ast.Unparen(call.Fun).(type) {
		case *ast.SelectorExpr:
			id = fn.Sel
		case *ast.IndexExpr: // jobs.Define[T](...)
			if sel, ok := fn.X.(*ast.SelectorExpr); ok {
				id = sel.Sel
			}
		}
		if id == nil {
			return
		}
		obj, ok := j.info.Uses[id].(*types.Func)
		if !ok || obj.Name() != "Define" || obj.Pkg() == nil || obj.Pkg().Path() != jobsPkg {
			return
		}
		inst, ok := j.info.Instances[id]
		if !ok || inst.TypeArgs.Len() != 1 {
			return
		}
		in := inst.TypeArgs.At(0)
		if _, basic := in.Underlying().(*types.Basic); basic {
			return // registered by web, or encoded by json/v2 without a codec
		}
		if !j.nameable(in) || unsupported(in) != "" {
			return
		}
		if k := typeKey(in); !seen[k] {
			seen[k] = true
			j.roots = append(j.roots, in)
		}
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CallExpr:
				addArgs(n)
			case *ast.FuncDecl:
				if obj, ok := j.info.Defs[n.Name].(*types.Func); ok {
					add(obj.Type().(*types.Signature))
				}
			case *ast.FuncLit:
				if tv, ok := j.info.Types[n]; ok {
					sig, _ := tv.Type.(*types.Signature)
					add(sig)
				}
			}
			return true
		})
	}
	slices.SortFunc(j.roots, func(a, b types.Type) int { return strings.Compare(typeKey(a), typeKey(b)) })
}

// register writes the codecs of the handler outputs and returns the
// statements that register them.
func (j *jsonGen) register() string {
	if len(j.roots) == 0 {
		return ""
	}
	j.g.importPath(webPkg, "web")
	var b strings.Builder
	for _, t := range j.roots {
		s := j.fn("", t)
		fmt.Fprintf(&b, "web.RegisterJSON(web.JSONCodec[%s]{Encode: tenonEncode%s, Decode: tenonDecode%s", j.typeExpr(t), s, s)
		fmt.Fprintf(&b, ",\nSchema: &web.Schema{JSON: %s, Components: tenonSchemas}", goString(j.schema(t)))
		b.WriteString("})\n")
	}
	j.emit()
	// Reflective: a root reaching a function that falls back.
	var regs strings.Builder
	for _, line := range strings.SplitAfter(b.String(), "})\n") {
		if line == "" {
			continue
		}
		s := line[strings.Index(line, "tenonEncode")+len("tenonEncode"):]
		s = s[:strings.IndexByte(s, ',')]
		if j.reaches(s, map[string]bool{}) {
			line = strings.Replace(line, "})", ", Reflective: true})", 1)
		}
		regs.WriteString(line)
	}
	return regs.String()
}

func (j *jsonGen) reaches(s string, seen map[string]bool) bool {
	if j.reflective[s] {
		return true
	}
	if seen[s] {
		return false
	}
	seen[s] = true
	return slices.ContainsFunc(j.deps[s], func(d string) bool { return j.reaches(d, seen) })
}
