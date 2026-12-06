package audit

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"regexp"
	"slices"
)

// RuleIDs are Tenon's rules, the IDs exceptions name.
var RuleIDs = []string{"sql-concat", "tls-insecure", "weak-rand", "raw-html", "server-timeouts", "method-by-name"}

var (
	// The query APIs: their functions and methods take the SQL text as a
	// string parameter named query. Tenon's data package is one: inside
	// it, queries are passed through or read from migration files.
	queryPkgs  = []string{"database/sql", dataPkg}
	randPkgs   = []string{"math/rand", "math/rand/v2"}
	secretName = regexp.MustCompile(`(?i)token|secret|key|nonce|password|session|csrf|otp`)
	rawTypes   = []string{"HTML", "JS", "URL", "CSS", "HTMLAttr"}
	serveFuncs = []string{"ListenAndServe", "ListenAndServeTLS", "Serve", "ServeTLS"}
)

const dataPkg = "github.com/smxgit/tenon/data"

// Rules runs Tenon's security rules on the packages.
func Rules(pkgs []*Package) []Finding {
	var out []Finding
	for _, p := range pkgs {
		r := ruler{p: p}
		r.prepare()
		for _, f := range p.Files {
			ast.PreorderStack(f, nil, func(n ast.Node, stack []ast.Node) bool {
				r.node(n, stack)
				return true
			})
		}
		out = append(out, r.out...)
	}
	return out
}

type ruler struct {
	p   *Package
	out []Finding
	// inits are the initial values of the package's variables; mutated
	// those assigned again, incremented or whose address is taken.
	inits   map[*types.Var]ast.Expr
	mutated map[*types.Var]bool
	// checking guards isConst against variables initialized from
	// themselves.
	checking map[*types.Var]bool
}

// prepare records how the package's variables are initialized and
// whether they change, so that a variable holding a constant counts as
// one.
func (r *ruler) prepare() {
	r.inits, r.mutated, r.checking = map[*types.Var]ast.Expr{}, map[*types.Var]bool{}, map[*types.Var]bool{}
	use := func(e ast.Expr) *types.Var {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok {
			return nil
		}
		v, _ := r.p.Info.Uses[id].(*types.Var)
		return v
	}
	def := func(id *ast.Ident, init ast.Expr) {
		if v, ok := r.p.Info.Defs[id].(*types.Var); ok {
			if _, seen := r.inits[v]; seen || init == nil {
				r.mutated[v] = true
				return
			}
			r.inits[v] = init
		}
	}
	for _, f := range r.p.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ValueSpec:
				for i, id := range n.Names {
					var init ast.Expr
					if len(n.Values) == len(n.Names) {
						init = n.Values[i]
					}
					def(id, init)
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && n.Tok == token.DEFINE && r.p.Info.Defs[id] != nil {
						var init ast.Expr
						if len(n.Rhs) == len(n.Lhs) {
							init = n.Rhs[i]
						}
						def(id, init)
					} else if v := use(lhs); v != nil {
						r.mutated[v] = true
					}
				}
			case *ast.IncDecStmt:
				if v := use(n.X); v != nil {
					r.mutated[v] = true
				}
			case *ast.UnaryExpr:
				if v := use(n.X); n.Op == token.AND && v != nil {
					r.mutated[v] = true
				}
			case *ast.RangeStmt:
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if id, ok := e.(*ast.Ident); ok {
						if v, ok := r.p.Info.Defs[id].(*types.Var); ok {
							r.mutated[v] = true
						} else if v := use(id); v != nil {
							r.mutated[v] = true
						}
					}
				}
			}
			return true
		})
	}
}

func (r *ruler) report(n ast.Node, rule, format string, args ...any) {
	file, line := place(r.p.Fset, r.p.Root, n.Pos())
	r.out = append(r.out, Finding{Check: "rules", Rule: rule, File: file, Line: line, Message: fmt.Sprintf(format, args...), Blocking: true})
}

func (r *ruler) node(n ast.Node, stack []ast.Node) {
	switch n := n.(type) {
	case *ast.CallExpr:
		r.call(n, stack)
	case *ast.CompositeLit:
		r.literal(n)
	case *ast.AssignStmt:
		for i, lhs := range n.Lhs {
			if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == "InsecureSkipVerify" && r.isTLSConfig(sel.X) &&
				i < len(n.Rhs) && !r.isFalse(n.Rhs[i]) {
				r.report(n, "tls-insecure", "InsecureSkipVerify turns off the check of the server's certificate")
			}
		}
	}
}

// callee returns the function or method a call names, if static.
func (r *ruler) callee(call *ast.CallExpr) *types.Func {
	var id *ast.Ident
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return nil
	}
	fn, _ := r.p.Info.Uses[id].(*types.Func)
	return fn
}

func (r *ruler) isConst(e ast.Expr) bool {
	if tv, ok := r.p.Info.Types[e]; ok && tv.Value != nil {
		return true
	}
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		// A variable of this package that keeps a constant initial value.
		v, ok := r.p.Info.Uses[e].(*types.Var)
		init, known := r.inits[v]
		if !ok || !known || r.mutated[v] || r.checking[v] {
			return false
		}
		r.checking[v] = true
		defer delete(r.checking, v)
		return r.isConst(init)
	case *ast.BinaryExpr:
		return e.Op == token.ADD && r.isConst(e.X) && r.isConst(e.Y)
	case *ast.CallExpr:
		fn := r.callee(e)
		if fn == nil || fn.Pkg() == nil {
			return false
		}
		switch {
		case fn.Pkg().Path() == "fmt" && fn.Name() == "Sprintf":
			// fmt.Sprintf of constants only builds a constant string.
			return !slices.ContainsFunc(e.Args, func(a ast.Expr) bool { return !r.isConst(a) })
		case fn.Pkg().Path() == dataPkg && fn.Name() == "InList":
			// The column and placeholders: constant but for their count.
			return len(e.Args) > 0 && r.isConst(e.Args[0])
		}
	}
	return false
}

func (r *ruler) isFalse(e ast.Expr) bool {
	tv, ok := r.p.Info.Types[e]
	return ok && tv.Value != nil && tv.Value.Kind() == constant.Bool && !constant.BoolVal(tv.Value)
}

func named(t types.Type, pkg, name string) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == pkg && n.Obj().Name() == name
}

func (r *ruler) isTLSConfig(e ast.Expr) bool {
	tv, ok := r.p.Info.Types[e]
	return ok && named(tv.Type, "crypto/tls", "Config")
}

func (r *ruler) literal(lit *ast.CompositeLit) {
	tv, ok := r.p.Info.Types[lit]
	if !ok {
		return
	}
	switch {
	case named(tv.Type, "crypto/tls", "Config"):
		for _, el := range lit.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok && isKey(kv, "InsecureSkipVerify") && !r.isFalse(kv.Value) {
				r.report(kv, "tls-insecure", "InsecureSkipVerify turns off the check of the server's certificate")
			}
		}
	case named(tv.Type, "net/http", "Server"):
		if !slices.ContainsFunc(lit.Elts, func(el ast.Expr) bool {
			kv, ok := el.(*ast.KeyValueExpr)
			return ok && isKey(kv, "ReadHeaderTimeout")
		}) {
			r.report(lit, "server-timeouts", "http.Server without ReadHeaderTimeout: a client can hold a connection forever (Slowloris)")
		}
	}
}

func isKey(kv *ast.KeyValueExpr, name string) bool {
	id, ok := kv.Key.(*ast.Ident)
	return ok && id.Name == name
}

func (r *ruler) call(call *ast.CallExpr, stack []ast.Node) {
	// Conversions: template.HTML(x) and friends.
	if tv, ok := r.p.Info.Types[call.Fun]; ok && tv.IsType() && len(call.Args) == 1 {
		for _, name := range rawTypes {
			if named(tv.Type, "html/template", name) && !r.isConst(call.Args[0]) {
				r.report(call, "raw-html", "template.%s of a non-constant value is inserted without escaping", name)
			}
		}
		return
	}
	fn := r.callee(call)
	if fn == nil || fn.Pkg() == nil {
		return
	}
	pkg, name := fn.Pkg().Path(), fn.Name()
	sig, _ := fn.Type().(*types.Signature)
	recv := sig != nil && sig.Recv() != nil
	switch {
	case slices.Contains(queryPkgs, pkg) && r.p.Path != dataPkg:
		if q := queryArg(sig, call); q != nil && !r.isConst(q) {
			r.report(call, "sql-concat", "the query of %s is built at run time: pass values as arguments (?) instead", name)
		}
	case slices.Contains(randPkgs, pkg):
		if target := secretTarget(stack); target != "" {
			r.report(call, "weak-rand", "%s.%s is predictable: use crypto/rand for %s", pkg, name, target)
		}
	case pkg == "net/http" && !recv && slices.Contains(serveFuncs, name):
		r.report(call, "server-timeouts", "http.%s has no timeouts: use an http.Server with ReadHeaderTimeout", name)
	case pkg == "reflect" && recv && name == "MethodByName":
		r.report(call, "method-by-name", "MethodByName keeps every exported method in the binary: the linker cannot remove dead code")
	case pkg == "reflect" && recv && name == "Method" && len(call.Args) == 1 && !r.isConst(call.Args[0]):
		r.report(call, "method-by-name", "Method with a computed index keeps every exported method in the binary")
	}
}

// queryArg returns the argument passed as the string parameter named
// query, if the function has one.
func queryArg(sig *types.Signature, call *ast.CallExpr) ast.Expr {
	if sig == nil {
		return nil
	}
	for i := range sig.Params().Len() {
		p := sig.Params().At(i)
		if b, ok := p.Type().(*types.Basic); ok && b.Kind() == types.String && p.Name() == "query" && i < len(call.Args) {
			return call.Args[i]
		}
	}
	return nil
}

// secretTarget returns the name a value at the top of stack goes to, when
// that name looks like a secret: the variable or field it is assigned to,
// or the function it is returned from.
func secretTarget(stack []ast.Node) string {
	match := func(name string) string {
		if secretName.MatchString(name) {
			return name
		}
		return ""
	}
	for i := len(stack) - 1; i >= 0; i-- {
		switch n := stack[i].(type) {
		case *ast.AssignStmt:
			for _, lhs := range n.Lhs {
				if name := match(exprName(lhs)); name != "" {
					return name
				}
			}
			return match(funcName(stack[:i]))
		case *ast.ValueSpec:
			for _, id := range n.Names {
				if name := match(id.Name); name != "" {
					return name
				}
			}
			return match(funcName(stack[:i]))
		case *ast.KeyValueExpr:
			if name := match(exprName(n.Key)); name != "" {
				return name
			}
		case *ast.ReturnStmt:
			return match(funcName(stack[:i]))
		case ast.Stmt:
			return ""
		}
	}
	return ""
}

// exprName returns the name a value is stored under: b for b[i], *b,
// b[:n] and (b).
func exprName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.IndexExpr:
		return exprName(e.X)
	case *ast.SliceExpr:
		return exprName(e.X)
	case *ast.StarExpr:
		return exprName(e.X)
	case *ast.ParenExpr:
		return exprName(e.X)
	}
	return ""
}

// funcName returns the name of the innermost function declaration in
// stack, "" inside a function literal.
func funcName(stack []ast.Node) string {
	for j := len(stack) - 1; j >= 0; j-- {
		switch f := stack[j].(type) {
		case *ast.FuncDecl:
			return f.Name.Name
		case *ast.FuncLit:
			return ""
		}
	}
	return ""
}
