package audit

import (
	"context"
	"go/ast"
	"go/types"
	"strings"
	"testing"
)

func TestLoadPackages(t *testing.T) {
	pkgs, findings, err := LoadPackages(context.Background(), "testdata/rules")
	if err != nil || len(findings) != 0 {
		t.Fatalf("%v %+v", err, findings)
	}
	var found bool
	for _, p := range pkgs {
		for _, f := range p.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "QueryContext" {
					fn, _ := p.Info.Uses[sel.Sel].(*types.Func)
					found = fn != nil && fn.FullName() == "(*database/sql.DB).QueryContext"
				}
				return true
			})
		}
	}
	if !found {
		t.Error("the call to (*sql.DB).QueryContext is not resolved")
	}
	if len(pkgs) != 2 {
		t.Errorf("%d packages, want the module's 2", len(pkgs))
	}
}

func TestLoadBroken(t *testing.T) {
	pkgs, findings, err := LoadPackages(context.Background(), "testdata/broken")
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 1 || findings[0].Check != "base" || !strings.Contains(findings[0].Message, "example.com/broken/bad") || !findings[0].Blocking {
		t.Errorf("findings %+v", findings)
	}
	if len(pkgs) != 1 || pkgs[0].Path != "example.com/broken/good" {
		t.Errorf("packages %v", pkgs)
	}
}
