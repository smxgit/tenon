// Package audit implements the checks of tenon audit: Tenon's security
// rules on the application's typed syntax trees, govulncheck, OSV for
// front-end assets, committed secrets and licences.
package audit

import (
	"go/ast"
	"go/token"
	"go/types"
	"path/filepath"
)

// Finding is one result of a check.
type Finding struct {
	// Check is base, rules, vulns, assets, secrets, licenses or doctor.
	Check string
	// Rule identifies what was found: a rule ID, an OSV ID, a licence.
	Rule string
	// File is a slash path relative to the module, Line its line; both
	// zero when the finding has no place in the sources.
	File    string
	Line    int
	Message string
	// Blocking findings fail the audit, unless Allowed.
	Blocking bool
	// Allowed is the reason of the exception that silences the finding.
	Allowed string
}

// Package is a type-checked package of the main module.
type Package struct {
	Path  string
	Fset  *token.FileSet
	Files []*ast.File
	Info  *types.Info
	Types *types.Package
	// Root is the module's directory: findings are relative to it.
	Root string
}

// place returns the file, relative to root, and line of pos.
func place(fset *token.FileSet, root string, pos token.Pos) (string, int) {
	p := fset.Position(pos)
	file := p.Filename
	if rel, err := filepath.Rel(root, file); err == nil {
		file = rel
	}
	return filepath.ToSlash(file), p.Line
}
