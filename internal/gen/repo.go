package gen

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const dataPkg = "github.com/smxgit/tenon/data"

// repoDir is an interface marked //tenon:repository table [Entity].
type repoDir struct {
	name, table, entity string
	pos                 token.Pos
	iface               *ast.InterfaceType
}

var sqlIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// column is a field of an entity.
type column struct {
	field, name                   string
	t                             types.Type
	pk, created, updated, version bool
	// scan is the type scanned into before a conversion to t, when
	// database/sql cannot fill t without reflection; "" otherwise.
	scan string
	// arg is how a value of t is passed: "%s", or a conversion.
	arg string
}

type entity struct {
	name                      string
	t                         types.Type
	cols                      []*column
	pk, created, updated, ver *column
}

func (e *entity) col(field string) *column {
	for _, c := range e.cols {
		if c.field == field {
			return c
		}
	}
	return nil
}

func (e *entity) names() string {
	var b []string
	for _, c := range e.cols {
		b = append(b, c.name)
	}
	return strings.Join(b, ", ")
}

// repoGen writes the implementations of the repositories of a package.
type repoGen struct {
	g        *generator
	pkg      *types.Package
	entities map[string]*entity // by type name, generated once each
	order    []string
}

func (r *repoGen) qual(p *types.Package) string {
	if p == r.pkg {
		return ""
	}
	return r.g.importPath(p.Path(), p.Name())
}

func (r *repoGen) typeExpr(t types.Type) string { return types.TypeString(t, r.qual) }

func (r *repoGen) errorf(pos token.Pos, format string, args ...any) {
	r.g.errorf(pos, format, args...)
}

func (r *repoGen) printf(format string, args ...any) { r.g.printf(format, args...) }

// snake turns a Go field name into a column name: CreatedAt, created_at;
// UserID, user_id.
func snake(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i, c := range rs {
		if unicode.IsUpper(c) {
			prevLower := i > 0 && (unicode.IsLower(rs[i-1]) || unicode.IsDigit(rs[i-1]))
			nextLower := i > 0 && i+1 < len(rs) && unicode.IsLower(rs[i+1]) && unicode.IsUpper(rs[i-1])
			if prevLower || nextLower {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(c))
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}

// entityOf reads the columns of an entity struct.
func (r *repoGen) entityOf(t types.Type, pos token.Pos) *entity {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		r.errorf(pos, "the entity %s must be a named struct", r.typeExpr(t))
		return nil
	}
	name := named.Obj().Name()
	if e, ok := r.entities[name]; ok {
		return e
	}
	st, ok := named.Underlying().(*types.Struct)
	if !ok || named.Obj().Pkg() != r.pkg {
		r.errorf(pos, "the entity %s must be a struct of this package", r.typeExpr(t))
		return nil
	}
	e := &entity{name: name, t: named}
	at := named.Obj().Pos()
	seen := map[string]bool{}
	for i := range st.NumFields() {
		f := st.Field(i)
		tag := reflect.StructTag(st.Tag(i)).Get("db")
		if tag == "-" {
			continue
		}
		if f.Embedded() {
			r.errorf(f.Pos(), "%s.%s: embedded fields are not columns", name, f.Name())
			continue
		}
		if !f.Exported() {
			continue
		}
		parts := strings.Split(tag, ",")
		c := &column{field: f.Name(), name: parts[0], t: f.Type()}
		if c.name == "" {
			c.name = snake(f.Name())
		}
		if !sqlIdent.MatchString(c.name) {
			r.errorf(f.Pos(), "%s.%s: column %q: use lowercase letters, digits and _", name, f.Name(), c.name)
		}
		if seen[c.name] {
			r.errorf(f.Pos(), "%s.%s: column %q twice", name, f.Name(), c.name)
		}
		seen[c.name] = true
		for _, o := range parts[1:] {
			switch o {
			case "pk":
				c.pk = true
			case "created":
				c.created = true
			case "updated":
				c.updated = true
			case "version":
				c.version = true
			default:
				r.errorf(f.Pos(), "%s.%s: unknown db option %q (pk, created, updated, version)", name, f.Name(), o)
			}
		}
		if !r.columnType(c) {
			r.errorf(f.Pos(), "%s.%s: unsupported column type %s (strings, booleans, integers, floats, []byte, time.Time, uuid.UUID, pointers to them, or named types of those)", name, f.Name(), r.typeExpr(c.t))
		}
		for _, k := range []struct {
			set  bool
			slot **column
			opt  string
		}{{c.pk, &e.pk, "pk"}, {c.created, &e.created, "created"}, {c.updated, &e.updated, "updated"}, {c.version, &e.ver, "version"}} {
			if !k.set {
				continue
			}
			if *k.slot != nil {
				r.errorf(f.Pos(), "%s: two fields are %s", name, k.opt)
			}
			*k.slot = c
		}
		if (c.created || c.updated) && !isNamed(c.t, "time", "Time") {
			r.errorf(f.Pos(), "%s.%s: created and updated fields are time.Time", name, f.Name())
		}
		if c.version && !isInteger(c.t) {
			r.errorf(f.Pos(), "%s.%s: a version field is an integer", name, f.Name())
		}
		e.cols = append(e.cols, c)
	}
	if len(e.cols) == 0 {
		r.errorf(at, "%s has no column", name)
	}
	r.entities[name] = e
	r.order = append(r.order, name)
	return e
}

func isInteger(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsInteger != 0
}

// columnType sets how a column is scanned and passed, and reports whether
// its type is supported.
func (r *repoGen) columnType(c *column) bool {
	c.arg = "%s"
	t := c.t
	if p, ok := t.(*types.Pointer); ok {
		elem := p.Elem()
		if b, ok := elem.(*types.Basic); ok {
			return b.Kind() == types.String || b.Kind() == types.Int64 || b.Kind() == types.Bool || b.Kind() == types.Float64
		}
		return isNamed(elem, "time", "Time") || isNamed(elem, "uuid", "UUID")
	}
	if isNamed(t, "time", "Time") || isNamed(t, "uuid", "UUID") || isByte(t) {
		return true
	}
	b, ok := t.Underlying().(*types.Basic)
	if !ok {
		if s, ok := t.Underlying().(*types.Slice); ok && isByteElem(s.Elem()) {
			if _, named := types.Unalias(t).(*types.Named); named {
				c.scan, c.arg = "[]byte", "[]byte(%s)"
			}
			return true
		}
		return false
	}
	var canon string
	switch {
	case b.Kind() == types.String:
		canon = "string"
	case b.Kind() == types.Bool:
		canon = "bool"
	case b.Kind() == types.Uint || b.Kind() == types.Uint64 || b.Kind() == types.Uintptr:
		return false // beyond int64: not every database has them
	case b.Info()&types.IsInteger != 0:
		canon = "int64"
	case b.Kind() == types.Float32 || b.Kind() == types.Float64:
		canon = "float64"
	default:
		return false
	}
	_, isBasic := t.(*types.Basic)
	if !isBasic || b.Name() != canon {
		// A named type or a small number: scanned into the canonical
		// type, converted on the way out and in.
		c.scan, c.arg = canon, canon+"(%s)"
	}
	return true
}

func isByteElem(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.Byte
}

// argOf is the argument expression of column c for the value v.
func (c *column) argOf(v string) string { return fmt.Sprintf(c.arg, v) }

// writeEntity writes the scanners of an entity: one for its column list,
// one by column names for queries written by hand.
func (r *repoGen) writeEntity(e *entity) {
	t := r.typeExpr(e.t)
	r.printf("\n// tenonScan%s reads a row of %s: %s.\n", e.name, e.name, e.names())
	r.printf("func tenonScan%s(r data.Row, e *%s) error {\n", e.name, t)
	var dests []string
	var after strings.Builder
	for i, c := range e.cols {
		if c.scan == "" {
			dests = append(dests, "&e."+c.field)
			continue
		}
		r.printf("\tvar v%d %s\n", i, c.scan)
		dests = append(dests, fmt.Sprintf("&v%d", i))
		fmt.Fprintf(&after, "\te.%s = %s(v%d)\n", c.field, r.typeExpr(c.t), i)
	}
	if after.Len() == 0 {
		r.printf("\treturn r.Scan(%s)\n}\n", strings.Join(dests, ", "))
	} else {
		r.printf("\tif err := r.Scan(%s); err != nil {\n\t\treturn err\n\t}\n%s\treturn nil\n}\n", strings.Join(dests, ", "), after.String())
	}

	r.printf("\n// tenonNamed%s scans the columns of %s a query returns, by name.\n", e.name, e.name)
	r.printf("func tenonNamed%s(cols []string) (func(data.Row, *%s) error, error) {\n", e.name, t)
	r.printf("\tidx := make([]int, len(cols))\n\tfor i, c := range cols {\n\t\tswitch c {\n")
	for i, c := range e.cols {
		r.printf("\t\tcase %q:\n\t\t\tidx[i] = %d\n", c.name, i)
	}
	r.printf("\t\tdefault:\n\t\t\treturn nil, fmt.Errorf(\"column %%q is not a field of %s\", c)\n\t\t}\n\t}\n", e.name)
	r.g.importPath("fmt", "fmt")
	r.printf("\treturn func(r data.Row, e *%s) error {\n", t)
	for i, c := range e.cols {
		if c.scan != "" {
			r.printf("\t\tvar v%d %s\n", i, c.scan)
		}
	}
	r.printf("\t\tdest := make([]any, len(idx))\n\t\tfor i, k := range idx {\n\t\t\tswitch k {\n")
	for i, c := range e.cols {
		if c.scan == "" {
			r.printf("\t\t\tcase %d:\n\t\t\t\tdest[i] = &e.%s\n", i, c.field)
		} else {
			r.printf("\t\t\tcase %d:\n\t\t\t\tdest[i] = &v%d\n", i, i)
		}
	}
	r.printf("\t\t\t}\n\t\t}\n\t\tif err := r.Scan(dest...); err != nil {\n\t\t\treturn err\n\t\t}\n")
	for i, c := range e.cols {
		if c.scan != "" {
			r.printf("\t\tif slices.Contains(idx, %d) {\n\t\t\te.%s = %s(v%d)\n\t\t}\n", i, c.field, r.typeExpr(c.t), i)
			r.g.importPath("slices", "slices")
		}
	}
	r.printf("\t\treturn nil\n\t}, nil\n}\n")
}

// repository writes the implementation of one repository interface.
func (r *repoGen) repository(d repoDir) {
	obj := r.pkg.Scope().Lookup(d.name)
	if obj == nil {
		return
	}
	iface, ok := obj.Type().Underlying().(*types.Interface)
	if !ok {
		r.errorf(d.pos, "%s: //tenon:repository goes on an interface", d.name)
		return
	}
	if !sqlIdent.MatchString(d.table) {
		r.errorf(d.pos, "%s: table %q: use lowercase letters, digits and _", d.name, d.table)
		return
	}
	if r.pkg.Scope().Lookup("New"+d.name) != nil {
		r.errorf(d.pos, "%s: New%s is written by tenon generate: remove it", d.name, d.name)
	}
	// The entity: from data.CRUD[T, ID], or named by the directive.
	var ent *entity
	crud := false
	for i := range iface.NumEmbeddeds() {
		n, ok := types.Unalias(iface.EmbeddedType(i)).(*types.Named)
		if ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == dataPkg && n.Obj().Name() == "CRUD" {
			crud = true
			ent = r.entityOf(n.TypeArgs().At(0), d.pos)
			if ent != nil && ent.pk == nil {
				r.errorf(d.pos, "%s: data.CRUD needs a primary key: tag a field of %s db:\",pk\"", d.name, ent.name)
				return
			}
			if ent != nil && !types.Identical(n.TypeArgs().At(1), ent.pk.t) {
				r.errorf(d.pos, "%s: the key of %s is %s, not %s", d.name, ent.name, r.typeExpr(ent.pk.t), r.typeExpr(n.TypeArgs().At(1)))
				return
			}
		}
	}
	if d.entity != "" {
		eo := r.pkg.Scope().Lookup(d.entity)
		if eo == nil {
			r.errorf(d.pos, "%s: no entity type %s", d.name, d.entity)
			return
		}
		if crud && ent != nil && ent.name != d.entity {
			r.errorf(d.pos, "%s: the directive names %s, data.CRUD %s", d.name, d.entity, ent.name)
			return
		}
		ent = r.entityOf(eo.Type(), d.pos)
	}
	if ent == nil {
		if !crud && d.entity == "" {
			r.errorf(d.pos, "%s: name the entity, //tenon:repository %s Entity, or embed data.CRUD[Entity, ID]", d.name, d.table)
		}
		return
	}
	queries := map[string]string{}
	positions := map[string]token.Pos{}
	for _, f := range d.iface.Methods.List {
		for _, n := range f.Names {
			positions[n.Name] = n.Pos()
			for _, c := range directives(f.Doc) {
				rest, ok := strings.CutPrefix(c.Text, directive+"query")
				if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
					r.errorf(c.Pos(), "%s.%s: only //tenon:query goes on a repository method", d.name, n.Name)
					continue
				}
				queries[n.Name] = strings.TrimSpace(queries[n.Name] + " " + strings.TrimSpace(rest))
			}
		}
	}

	impl := "tenon" + d.name
	r.printf("\n// New%s returns the %s of the database db, on table %s.\nfunc New%s(db *data.DB) %s { return &%s{db: db} }\n", d.name, d.name, d.table, d.name, d.name, impl)
	r.printf("\n// %s implements %s.\ntype %s struct{ db *data.DB }\n", impl, d.name, impl)
	rg := &repoWriter{repoGen: r, iface: d.name, impl: impl, table: d.table, e: ent}
	if crud {
		rg.crud()
	}
	for i := range iface.NumMethods() {
		m := iface.Method(i)
		if crud && crudMethods[m.Name()] {
			continue
		}
		pos := positions[m.Name()]
		if !pos.IsValid() {
			pos = d.pos
		}
		sig := m.Type().(*types.Signature)
		if q, ok := queries[m.Name()]; ok {
			rg.query(m.Name(), sig, q, pos)
		} else {
			rg.derived(m.Name(), sig, pos)
		}
	}
}

var crudMethods = map[string]bool{"FindByID": true, "FindAll": true, "Insert": true, "Update": true, "Save": true, "DeleteByID": true, "Count": true, "ExistsByID": true}

// repoWriter writes the methods of one repository.
type repoWriter struct {
	*repoGen
	iface, impl, table string
	e                  *entity
}

func (w *repoWriter) method(name, params, results string) {
	w.printf("\n// %s implements %s.%s.\nfunc (r *%s) %s(%s) %s {\n", name, w.iface, name, w.impl, name, params, results)
}

func (w *repoWriter) crud() {
	e, t, pk := w.e, w.typeExpr(w.e.t), w.e.pk
	idT := w.typeExpr(pk.t)
	sel := "SELECT " + e.names() + " FROM " + w.table
	w.g.importPath("context", "context")

	w.method("FindByID", "ctx context.Context, id "+idT, "("+t+", error)")
	w.printf("\treturn data.One(ctx, r.db, tenonScan%s, %q, %s)\n}\n", e.name, sel+" WHERE "+pk.name+" = ?", pk.argOf("id"))

	w.method("FindAll", "ctx context.Context", "([]"+t+", error)")
	w.printf("\treturn data.All(ctx, r.db, tenonScan%s, %q)\n}\n", e.name, sel+" ORDER BY "+pk.name)

	w.method("Count", "ctx context.Context", "(int64, error)")
	w.printf("\tvar n int64\n\terr := r.db.QueryRow(ctx, %q).Scan(&n)\n\treturn n, err\n}\n", "SELECT COUNT(*) FROM "+w.table)

	w.method("ExistsByID", "ctx context.Context, id "+idT, "(bool, error)")
	w.printf("\treturn tenonExists(ctx, r.db, %q, %s)\n}\n", "SELECT 1 FROM "+w.table+" WHERE "+pk.name+" = ?", pk.argOf("id"))
	w.g.needExists = true

	w.method("DeleteByID", "ctx context.Context, id "+idT, "error")
	w.printf("\treturn data.Affected(r.db.Exec(ctx, %q, %s))\n}\n", "DELETE FROM "+w.table+" WHERE "+pk.name+" = ?", pk.argOf("id"))

	// Insert: the timestamps, the version, a new key; e changes only once
	// the row is in.
	w.method("Insert", "ctx context.Context, e *"+t, "error")
	w.printf("\tv := *e\n")
	w.stamp(true)
	if e.ver != nil {
		w.printf("\tv.%s = 1\n", e.ver.field)
	}
	var cols, ph, args, colsNoPK, phNoPK, argsNoPK []string
	for _, c := range e.cols {
		cols, ph, args = append(cols, c.name), append(ph, "?"), append(args, c.argOf("v."+c.field))
		if c != pk {
			colsNoPK, phNoPK, argsNoPK = append(colsNoPK, c.name), append(phNoPK, "?"), append(argsNoPK, c.argOf("v."+c.field))
		}
	}
	insert := func(cols, ph []string) string {
		return "INSERT INTO " + w.table + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(ph, ", ") + ")"
	}
	switch {
	case isNamed(pk.t, "uuid", "UUID"):
		w.printf("\tif v.%s == (uuid.UUID{}) {\n\t\tv.%s = uuid.NewV7()\n\t}\n", pk.field, pk.field)
		w.g.importPath("uuid", "uuid")
	case isInteger(pk.t):
		w.printf("\tif v.%s == 0 {\n\t\tid, err := r.db.InsertID(ctx, %q, %q, %s)\n\t\tif err != nil {\n\t\t\treturn err\n\t\t}\n\t\tv.%s = %s(id)\n\t\t*e = v\n\t\treturn nil\n\t}\n",
			pk.field, insert(colsNoPK, phNoPK), pk.name, strings.Join(argsNoPK, ", "), pk.field, w.typeExpr(pk.t))
	}
	w.printf("\tif _, err := r.db.Exec(ctx, %q, %s); err != nil {\n\t\treturn err\n\t}\n\t*e = v\n\treturn nil\n}\n", insert(cols, ph), strings.Join(args, ", "))

	// Update: every column but the key and the creation time; with a
	// version, only the row as it was read.
	w.method("Update", "ctx context.Context, e *"+t, "error")
	w.printf("\tv := *e\n")
	w.stamp(false)
	var set, uargs []string
	for _, c := range e.cols {
		if c == pk || c.created {
			continue
		}
		set = append(set, c.name+" = ?")
		if c.version {
			w.printf("\tv.%s = e.%s + 1\n", c.field, c.field)
		}
		uargs = append(uargs, c.argOf("v."+c.field))
	}
	where := " WHERE " + pk.name + " = ?"
	uargs = append(uargs, pk.argOf("v."+pk.field))
	if e.ver != nil {
		where += " AND " + e.ver.name + " = ?"
		uargs = append(uargs, e.ver.argOf("e."+e.ver.field))
	}
	if len(set) == 0 {
		w.printf("\t_ = ctx\n\treturn nil\n}\n")
	} else {
		w.printf("\terr := data.Affected(r.db.Exec(ctx, %q, %s))\n", "UPDATE "+w.table+" SET "+strings.Join(set, ", ")+where, strings.Join(uargs, ", "))
		if e.ver != nil {
			w.printf("\tif errors.Is(err, data.ErrNotFound) {\n\t\tif ok, xerr := r.ExistsByID(ctx, e.%s); xerr != nil {\n\t\t\treturn xerr\n\t\t} else if ok {\n\t\t\treturn data.ErrConflict\n\t\t}\n\t}\n", pk.field)
			w.g.importPath("errors", "errors")
		}
		w.printf("\tif err != nil {\n\t\treturn err\n\t}\n\t*e = v\n\treturn nil\n}\n")
	}

	w.method("Save", "ctx context.Context, e *"+t, "error")
	w.printf("\tvar zero %s\n\tif e.%s == zero {\n\t\treturn r.Insert(ctx, e)\n\t}\n\treturn r.Update(ctx, e)\n}\n", idT, pk.field)
}

// stamp sets the created (on insert) and updated times of v.
func (w *repoWriter) stamp(insert bool) {
	if (insert && w.e.created != nil) || w.e.updated != nil {
		w.printf("\tnow := time.Now().UTC().Truncate(time.Microsecond)\n")
		w.g.importPath("time", "time")
	}
	if insert && w.e.created != nil {
		w.printf("\tv.%s = now\n", w.e.created.field)
	}
	if w.e.updated != nil {
		w.printf("\tv.%s = now\n", w.e.updated.field)
	}
}

// pred is one condition of a derived query.
type pred struct {
	col        *column
	op         string
	ignoreCase bool
	or         bool // joined to the previous one by OR
}

// operators, longest first so that a prefix does not win.
var operators = []string{
	"IsNotNull", "NotNull", "IsNull", "Null",
	"LessThanEqual", "LessThan", "GreaterThanEqual", "GreaterThan",
	"Between", "Before", "After",
	"NotLike", "Like", "StartingWith", "StartsWith", "EndingWith", "EndsWith",
	"NotContaining", "Containing", "Contains",
	"NotIn", "In", "IsTrue", "True", "IsFalse", "False",
	"IsNot", "Not", "Is", "Equals",
}

// opArgs is the number of parameters an operator takes.
func opArgs(op string) int {
	switch op {
	case "IsNotNull", "NotNull", "IsNull", "Null", "IsTrue", "True", "IsFalse", "False":
		return 0
	case "Between":
		return 2
	}
	return 1
}

// derivedQuery is a method name read: FindFirstByOwnerAndDoneOrderByTitleDesc.
type derivedQuery struct {
	action string // Find, Count, Exists, Delete
	limit  int
	preds  []pred
	order  []string
}

// parseDerived reads a method name against the entity's fields.
func parseDerived(name string, e *entity) (*derivedQuery, error) {
	q := &derivedQuery{}
	rest := name
	for _, a := range []string{"Find", "Count", "Exists", "Delete"} {
		if r, ok := strings.CutPrefix(rest, a); ok {
			q.action, rest = a, r
			break
		}
	}
	if q.action == "" {
		return nil, fmt.Errorf("a repository method starts with Find, Count, Exists or Delete, or has a //tenon:query")
	}
	if q.action == "Find" {
		if r, ok := strings.CutPrefix(rest, "First"); ok {
			q.limit, rest = 1, r
		} else if r, ok := strings.CutPrefix(rest, "Top"); ok {
			i := 0
			for i < len(r) && r[i] >= '0' && r[i] <= '9' {
				i++
			}
			n, err := strconv.Atoi(r[:i])
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("Top needs a number: FindTop10By…")
			}
			q.limit, rest = n, r[i:]
		}
	}
	rest = strings.TrimPrefix(rest, "All")
	var criteria, order string
	if i := strings.Index(rest, "OrderBy"); i >= 0 {
		criteria, order = rest[:i], rest[i+len("OrderBy"):]
		if order == "" {
			return nil, fmt.Errorf("OrderBy needs a field")
		}
	} else {
		criteria = rest
	}
	if criteria == "By" && order != "" { // FindAllByOrderByTitle, as Spring Data writes it
		criteria = ""
	}
	if criteria != "" {
		c, ok := strings.CutPrefix(criteria, "By")
		if !ok || c == "" {
			return nil, fmt.Errorf("expected By and a field after %s", q.action)
		}
		criteria = c
	}
	if order != "" && q.action != "Find" {
		return nil, fmt.Errorf("OrderBy goes with Find only")
	}
	// Fields by length, longest first.
	fields := make([]string, 0, len(e.cols))
	for _, c := range e.cols {
		fields = append(fields, c.field)
	}
	slices.SortFunc(fields, func(a, b string) int { return len(b) - len(a) })
	longest := func(s string) string {
		for _, f := range fields {
			if strings.HasPrefix(s, f) {
				return f
			}
		}
		return ""
	}
	afterJoin := false
	for s, or := criteria, false; s != ""; {
		f := longest(s)
		if f == "" {
			return nil, fmt.Errorf("%q does not start with a field of %s", s, e.name)
		}
		s = s[len(f):]
		p := pred{col: e.col(f), op: "Equals", or: or}
		for _, op := range operators {
			if r, ok := strings.CutPrefix(s, op); ok {
				p.op, s = op, r
				break
			}
		}
		for _, ic := range []string{"IgnoreCase", "IgnoringCase"} {
			if r, ok := strings.CutPrefix(s, ic); ok {
				p.ignoreCase, s = true, r
			}
		}
		q.preds = append(q.preds, p)
		afterJoin = true
		switch {
		case s == "":
			afterJoin = false
		case strings.HasPrefix(s, "And"):
			s, or = s[3:], false
		case strings.HasPrefix(s, "Or"):
			s, or = s[2:], true
		default:
			return nil, fmt.Errorf("unexpected %q after %s: an operator, And or Or", s, f)
		}
	}
	if afterJoin {
		return nil, fmt.Errorf("a field must follow And or Or")
	}
	for s := order; s != ""; {
		f := longest(s)
		if f == "" {
			return nil, fmt.Errorf("OrderBy: %q does not start with a field of %s", s, e.name)
		}
		s = s[len(f):]
		dir := ""
		if r, ok := strings.CutPrefix(s, "Desc"); ok {
			dir, s = " DESC", r
		} else {
			s = strings.TrimPrefix(s, "Asc")
		}
		q.order = append(q.order, e.col(f).name+dir)
	}
	return q, nil
}

// sqlBuilder is a query made of literal SQL and Go expressions that
// return SQL (IN lists), with its arguments: expressions, or statements
// that append to args.
type sqlBuilder struct {
	parts []string // Go expressions; literals quoted
	lits  []bool
	args  []string
	loops bool // some arguments are appended by statements
}

func (b *sqlBuilder) sql(s string) {
	if n := len(b.parts); n > 0 && b.lits[n-1] {
		prev, _ := strconv.Unquote(b.parts[n-1])
		b.parts[n-1] = strconv.Quote(prev + s)
		return
	}
	b.parts, b.lits = append(b.parts, strconv.Quote(s)), append(b.lits, true)
}

func (b *sqlBuilder) expr(e string) {
	b.parts, b.lits = append(b.parts, e), append(b.lits, false)
}

func (b *sqlBuilder) arg(e ...string) {
	for _, a := range e {
		if b.loops {
			a = "args = append(args, " + a + ")"
		}
		b.args = append(b.args, a)
	}
}

func (b *sqlBuilder) loop(stmt string) {
	if !b.loops {
		// Earlier arguments become statements too.
		for i, a := range b.args {
			b.args[i] = "args = append(args, " + a + ")"
		}
		b.loops = true
	}
	b.args = append(b.args, stmt)
}

// query returns the Go expression of the SQL text.
func (b *sqlBuilder) query() string { return strings.Join(b.parts, " + ") }

// call returns the statements that prepare the arguments, and the
// arguments as written after the query in a call.
func (b *sqlBuilder) call() (prep, list string) {
	if !b.loops {
		if len(b.args) == 0 {
			return "", ""
		}
		return "", ", " + strings.Join(b.args, ", ")
	}
	var p strings.Builder
	p.WriteString("\tvar args []any\n")
	for _, a := range b.args {
		p.WriteString("\t" + a + "\n")
	}
	return p.String(), ", args..."
}

// derived writes a method whose query its name describes.
func (w *repoWriter) derived(name string, sig *types.Signature, pos token.Pos) {
	q, err := parseDerived(name, w.e)
	if err != nil {
		w.errorf(pos, "%s.%s: %v", w.iface, name, err)
		return
	}
	params, ok := w.params(name, sig, pos)
	if !ok {
		return
	}
	// The parameters: one per operand, and a data.Page last for a slice.
	var page string
	ops := params
	if n := len(ops); n > 0 && isNamed(ops[n-1].Type(), dataPkg, "Page") {
		page, ops = ops[n-1].Name(), ops[:n-1]
	}
	need := 0
	for _, p := range q.preds {
		need += opArgs(p.op)
	}
	if len(ops) != need {
		w.errorf(pos, "%s.%s: the name needs %d parameters after ctx, it has %d", w.iface, name, need, len(ops))
		return
	}
	fail := func(format string, args ...any) {
		w.errorf(pos, "%s.%s: %s", w.iface, name, fmt.Sprintf(format, args...))
	}
	t := w.typeExpr(w.e.t)
	b := &sqlBuilder{}
	switch q.action {
	case "Find":
		b.sql("SELECT " + w.e.names() + " FROM " + w.table)
	case "Count":
		b.sql("SELECT COUNT(*) FROM " + w.table)
	case "Exists":
		b.sql("SELECT 1 FROM " + w.table)
	case "Delete":
		b.sql("DELETE FROM " + w.table)
	}
	if len(q.preds) > 0 {
		b.sql(" WHERE ")
	}
	k := 0
	cmp := map[string]string{"Equals": "=", "Is": "=", "Not": "<>", "IsNot": "<>", "LessThan": "<", "Before": "<",
		"LessThanEqual": "<=", "GreaterThan": ">", "After": ">", "GreaterThanEqual": ">="}
	for i, p := range q.preds {
		if i > 0 {
			if p.or {
				b.sql(" OR ")
			} else {
				b.sql(" AND ")
			}
		}
		c := p.col
		operand := ops[k : k+opArgs(p.op)]
		k += len(operand)
		isString := func() bool {
			bt, ok := c.t.Underlying().(*types.Basic)
			return ok && bt.Kind() == types.String
		}
		check := func(v *types.Var) bool {
			if types.AssignableTo(v.Type(), c.t) {
				return true
			}
			if ptr, ok := c.t.(*types.Pointer); ok && types.AssignableTo(v.Type(), ptr.Elem()) {
				return true
			}
			fail("parameter %s is %s, the field %s is %s", v.Name(), w.typeExpr(v.Type()), c.field, w.typeExpr(c.t))
			return false
		}
		argOf := func(v *types.Var) string {
			if _, isPtr := c.t.(*types.Pointer); isPtr {
				return v.Name()
			}
			return c.argOf(v.Name())
		}
		lower := func(s string) string {
			if p.ignoreCase {
				return "LOWER(" + s + ")"
			}
			return s
		}
		if p.ignoreCase && !isString() {
			fail("IgnoreCase applies to string fields")
			return
		}
		switch p.op {
		case "IsNull", "Null":
			b.sql(c.name + " IS NULL")
		case "IsNotNull", "NotNull":
			b.sql(c.name + " IS NOT NULL")
		case "True", "IsTrue", "False", "IsFalse":
			if bt, ok := c.t.Underlying().(*types.Basic); !ok || bt.Kind() != types.Bool {
				fail("True and False apply to bool fields")
				return
			}
			b.sql(c.name + " = ?")
			b.arg(strconv.FormatBool(strings.HasSuffix(p.op, "True")))
		case "Between":
			if !check(operand[0]) || !check(operand[1]) {
				return
			}
			b.sql(c.name + " BETWEEN ? AND ?")
			b.arg(argOf(operand[0]), argOf(operand[1]))
		case "Like", "NotLike", "StartingWith", "StartsWith", "EndingWith", "EndsWith", "Containing", "Contains", "NotContaining":
			if !isString() {
				fail("%s applies to string fields", p.op)
				return
			}
			if !check(operand[0]) {
				return
			}
			like := " LIKE "
			if strings.HasPrefix(p.op, "Not") {
				like = " NOT LIKE "
			}
			v := operand[0].Name()
			if _, named := types.Unalias(operand[0].Type()).(*types.Named); named {
				v = "string(" + v + ")"
			}
			escape := " ESCAPE '!'"
			switch strings.TrimPrefix(p.op, "Not") {
			case "Like":
				escape = "" // the parameter is the pattern
			case "StartingWith", "StartsWith":
				v = `data.Like("", ` + v + `, "%")`
			case "EndingWith", "EndsWith":
				v = `data.Like("%", ` + v + `, "")`
			default:
				v = `data.Like("%", ` + v + `, "%")`
			}
			b.sql(lower(c.name) + like + lower("?") + escape)
			b.arg(v)
		case "In", "NotIn":
			s, ok := operand[0].Type().Underlying().(*types.Slice)
			if !ok || !types.AssignableTo(s.Elem(), c.t) {
				fail("parameter %s of %s is a slice of %s", operand[0].Name(), p.op, w.typeExpr(c.t))
				return
			}
			b.expr(fmt.Sprintf("data.InList(%q, len(%s), %t)", c.name, operand[0].Name(), p.op == "NotIn"))
			b.loop(fmt.Sprintf("for _, v := range %s {\n\t\targs = append(args, %s)\n\t}", operand[0].Name(), c.argOf("v")))
		default:
			if !check(operand[0]) {
				return
			}
			b.sql(lower(c.name) + " " + cmp[p.op] + " " + lower("?"))
			b.arg(argOf(operand[0]))
		}
	}
	res := sig.Results()
	resT := func(i int) types.Type { return res.At(i).Type() }
	isErr := func(i int) bool {
		return res.Len() > i && types.Identical(resT(i), types.Universe.Lookup("error").Type())
	}
	wrong := func(want string) { fail("%s methods return %s", q.action, want) }
	order := ""
	if len(q.order) > 0 {
		order = " ORDER BY " + strings.Join(q.order, ", ")
	} else if w.e.pk != nil {
		order = " ORDER BY " + w.e.pk.name
	}
	var results, body string
	switch q.action {
	case "Find":
		switch {
		case res.Len() == 2 && isErr(1) && types.Identical(resT(0), w.e.t):
			results = "(" + t + ", error)"
			if page != "" {
				fail("a data.Page parameter returns data.Slice[%s]", t)
				return
			}
			if q.limit > 0 || len(q.order) > 0 {
				b.sql(order + " LIMIT 1")
			}
			prep, list := b.call()
			body = fmt.Sprintf("%s\treturn data.One(ctx, r.db, tenonScan%s, %s%s)\n", prep, w.e.name, b.query(), list)
		case res.Len() == 2 && isErr(1) && isSliceOf(resT(0), w.e.t):
			results = "([]" + t + ", error)"
			if page != "" {
				fail("a data.Page parameter returns data.Slice[%s]", t)
				return
			}
			b.sql(order)
			if q.limit > 0 {
				b.sql(" LIMIT " + strconv.Itoa(q.limit))
			}
			prep, list := b.call()
			body = fmt.Sprintf("%s\treturn data.All(ctx, r.db, tenonScan%s, %s%s)\n", prep, w.e.name, b.query(), list)
		case res.Len() == 2 && isErr(1) && isSliceType(resT(0), w.e.t):
			results = "(data.Slice[" + t + "], error)"
			if page == "" {
				fail("a data.Slice result needs a data.Page parameter, last")
				return
			}
			if q.limit > 0 {
				fail("First and Top do not go with a data.Page")
				return
			}
			b.sql(order + " LIMIT ? OFFSET ?")
			b.arg("limit", "offset")
			prep, list := b.call()
			body = fmt.Sprintf("\tlimit, offset := data.PageArgs(%s)\n%s\titems, err := data.All(ctx, r.db, tenonScan%s, %s%s)\n\tif err != nil {\n\t\treturn data.Slice[%s]{}, err\n\t}\n\treturn data.SliceOf(items, %s), nil\n",
				page, prep, w.e.name, b.query(), list, t, page)
		default:
			wrong(fmt.Sprintf("(%s, error), ([]%s, error) or (data.Slice[%s], error)", t, t, t))
			return
		}
	default:
		if page != "" {
			fail("a data.Page goes with Find")
			return
		}
		switch {
		case q.action == "Count" && res.Len() == 2 && isErr(1) && types.Identical(resT(0), types.Typ[types.Int64]):
			results = "(int64, error)"
			prep, list := b.call()
			body = fmt.Sprintf("%s\tvar n int64\n\terr := r.db.QueryRow(ctx, %s%s).Scan(&n)\n\treturn n, err\n", prep, b.query(), list)
		case q.action == "Exists" && res.Len() == 2 && isErr(1) && types.Identical(resT(0), types.Typ[types.Bool]):
			results = "(bool, error)"
			b.sql(" LIMIT 1")
			prep, list := b.call()
			body = fmt.Sprintf("%s\treturn tenonExists(ctx, r.db, %s%s)\n", prep, b.query(), list)
			w.g.needExists = true
		case q.action == "Delete" && res.Len() == 1 && isErr(0):
			results = "error"
			prep, list := b.call()
			body = fmt.Sprintf("%s\t_, err := r.db.Exec(ctx, %s%s)\n\treturn err\n", prep, b.query(), list)
		case q.action == "Delete" && res.Len() == 2 && isErr(1) && types.Identical(resT(0), types.Typ[types.Int64]):
			results = "(int64, error)"
			prep, list := b.call()
			body = fmt.Sprintf("%s\tres, err := r.db.Exec(ctx, %s%s)\n\tif err != nil {\n\t\treturn 0, err\n\t}\n\treturn res.RowsAffected()\n", prep, b.query(), list)
		default:
			wrong(map[string]string{"Count": "(int64, error)", "Exists": "(bool, error)", "Delete": "error or (int64, error)"}[q.action])
			return
		}
	}
	w.method(name, w.paramList(params), results)
	w.printf("%s}\n", body)
}

func isSliceOf(t, elem types.Type) bool {
	s, ok := t.(*types.Slice)
	return ok && types.Identical(s.Elem(), elem)
}

// isSliceType reports data.Slice[elem].
func isSliceType(t, elem types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == dataPkg && n.Obj().Name() == "Slice" &&
		n.TypeArgs().Len() == 1 && types.Identical(n.TypeArgs().At(0), elem)
}

// params checks that a method takes a context first, and returns the
// others, named p0, p1… when the interface does not name them.
func (w *repoWriter) params(name string, sig *types.Signature, pos token.Pos) ([]*types.Var, bool) {
	ps := sig.Params()
	if ps.Len() == 0 || !isNamed(ps.At(0).Type(), "context", "Context") {
		w.errorf(pos, "%s.%s: the first parameter is a context.Context", w.iface, name)
		return nil, false
	}
	if sig.Variadic() {
		w.errorf(pos, "%s.%s: variadic parameters are not supported", w.iface, name)
		return nil, false
	}
	var out []*types.Var
	for i := 1; i < ps.Len(); i++ {
		v := ps.At(i)
		n := v.Name()
		if n == "" || n == "_" || reservedParam[n] {
			n = fmt.Sprintf("p%d", i)
		}
		out = append(out, types.NewParam(v.Pos(), v.Pkg(), n, v.Type()))
	}
	return out, true
}

// reservedParam are names the generated methods use for themselves.
var reservedParam = map[string]bool{"ctx": true, "args": true, "q": true, "r": true, "limit": true, "offset": true,
	"res": true, "err": true, "n": true, "items": true, "e": true, "v": true, "now": true, "zero": true, "data": true}

func (w *repoWriter) paramList(ps []*types.Var) string {
	parts := []string{"ctx context.Context"}
	for _, p := range ps {
		parts = append(parts, p.Name()+" "+w.typeExpr(p.Type()))
	}
	return strings.Join(parts, ", ")
}

// query writes a method that runs the SQL of its //tenon:query.
func (w *repoWriter) query(name string, sig *types.Signature, sqlText string, pos token.Pos) {
	if sqlText == "" {
		w.errorf(pos, "%s.%s: //tenon:query needs the SQL", w.iface, name)
		return
	}
	params, ok := w.params(name, sig, pos)
	if !ok {
		return
	}
	if n := placeholders(sqlText); n != len(params) {
		w.errorf(pos, "%s.%s: the query has %d parameters (?), the method %d after ctx", w.iface, name, n, len(params))
		return
	}
	var args []string
	for _, p := range params {
		if c := w.argConv(p.Type()); c != "" {
			args = append(args, fmt.Sprintf(c, p.Name()))
		} else {
			w.errorf(pos, "%s.%s: parameter %s: unsupported type %s", w.iface, name, p.Name(), w.typeExpr(p.Type()))
			return
		}
	}
	argList := ""
	if len(args) > 0 {
		argList = ", " + strings.Join(args, ", ")
	}
	t := w.typeExpr(w.e.t)
	res := sig.Results()
	isErr := func(i int) bool {
		return res.Len() > i && types.Identical(res.At(i).Type(), types.Universe.Lookup("error").Type())
	}
	selects := isSelect(sqlText)
	var results string
	var body string
	switch {
	case res.Len() == 1 && isErr(0) && !selects:
		results = "error"
		body = fmt.Sprintf("\t_, err := r.db.Exec(ctx, %q%s)\n\treturn err\n", sqlText, argList)
	case res.Len() == 2 && isErr(1) && !selects && types.Identical(res.At(0).Type(), types.Typ[types.Int64]):
		results = "(int64, error)"
		body = fmt.Sprintf("\tres, err := r.db.Exec(ctx, %q%s)\n\tif err != nil {\n\t\treturn 0, err\n\t}\n\treturn res.RowsAffected()\n", sqlText, argList)
	case res.Len() == 2 && isErr(1) && selects && isSliceOf(res.At(0).Type(), w.e.t):
		results = "([]" + t + ", error)"
		body = fmt.Sprintf("\treturn data.AllNamed(ctx, r.db, tenonNamed%s, %q%s)\n", w.e.name, sqlText, argList)
	case res.Len() == 2 && isErr(1) && selects && types.Identical(res.At(0).Type(), w.e.t):
		results = "(" + t + ", error)"
		body = fmt.Sprintf("\treturn data.OneNamed(ctx, r.db, tenonNamed%s, %q%s)\n", w.e.name, sqlText, argList)
	case res.Len() == 2 && isErr(1) && selects && scalar(res.At(0).Type()):
		rt := w.typeExpr(res.At(0).Type())
		results = "(" + rt + ", error)"
		body = fmt.Sprintf("\tvar v %s\n\terr := r.db.QueryRow(ctx, %q%s).Scan(&v)\n\treturn v, err\n", rt, sqlText, argList)
	default:
		if selects {
			w.errorf(pos, "%s.%s: a SELECT returns (%s, error), ([]%s, error) or (a scalar, error)", w.iface, name, t, t)
		} else {
			w.errorf(pos, "%s.%s: a statement returns error or (int64, error)", w.iface, name)
		}
		return
	}
	w.method(name, w.paramList(params), results)
	w.printf("%s}\n", body)
}

// scalar reports the types a one-column SELECT scans into without
// reflection.
func scalar(t types.Type) bool {
	if isNamed(t, "time", "Time") || isNamed(t, "uuid", "UUID") {
		return true
	}
	b, ok := t.(*types.Basic)
	return ok && (b.Kind() == types.String || b.Kind() == types.Int64 || b.Kind() == types.Bool || b.Kind() == types.Float64 || b.Kind() == types.Int)
}

// argConv is how a parameter of a hand-written query is passed: "%s",
// or a conversion of a named type; "" when it is not supported.
func (w *repoWriter) argConv(t types.Type) string {
	c := &column{t: t}
	if !w.columnType(c) {
		return ""
	}
	return c.arg
}

func isSelect(q string) bool {
	f := strings.Fields(q)
	return len(f) > 0 && (strings.EqualFold(f[0], "SELECT") || strings.EqualFold(f[0], "WITH"))
}

// placeholders counts the ? of a query outside quotes and comments; ??
// is a literal question mark.
func placeholders(q string) int {
	n := 0
	for i := 0; i < len(q); i++ {
		switch c := q[i]; {
		case c == '\'' || c == '"' || c == '`':
			j := strings.IndexByte(q[i+1:], c)
			if j < 0 {
				return n
			}
			i += j + 1
		case c == '-' && i+1 < len(q) && q[i+1] == '-':
			j := strings.IndexByte(q[i:], '\n')
			if j < 0 {
				return n
			}
			i += j
		case c == '/' && i+1 < len(q) && q[i+1] == '*':
			j := strings.Index(q[i+2:], "*/")
			if j < 0 {
				return n
			}
			i += j + 3
		case c == '?':
			if i+1 < len(q) && q[i+1] == '?' {
				i++
				continue
			}
			n++
		}
	}
	return n
}

// run writes every repository of the package.
func (r *repoGen) run(dirs []repoDir) {
	slices.SortFunc(dirs, func(a, b repoDir) int { return strings.Compare(a.name, b.name) })
	start := r.g.body.Len()
	for _, d := range dirs {
		r.repository(d)
	}
	if r.g.body.Len() == start {
		return
	}
	repos := r.g.body.String()[start:]
	r.g.body.Truncate(start)
	for _, name := range r.order {
		r.writeEntity(r.entities[name])
	}
	r.g.body.WriteString(repos)
	if r.g.needExists {
		r.printf("\n// tenonExists reports whether a query returns a row.\nfunc tenonExists(ctx context.Context, db *data.DB, q string, args ...any) (bool, error) {\n\tvar one int64\n\terr := db.QueryRow(ctx, q, args...).Scan(&one)\n\tif errors.Is(err, data.ErrNotFound) {\n\t\treturn false, nil\n\t}\n\treturn err == nil, err\n}\n")
		r.g.importPath("errors", "errors")
		r.g.importPath("context", "context")
	}
	r.g.importPath(dataPkg, "data")
}
