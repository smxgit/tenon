package audit

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// listed is a package as go list -json prints it.
type listed struct {
	ImportPath string            `json:"ImportPath"`
	Name       string            `json:"Name"`
	Dir        string            `json:"Dir"`
	GoFiles    []string          `json:"GoFiles"`
	CgoFiles   []string          `json:"CgoFiles"`
	Export     string            `json:"Export"`
	ImportMap  map[string]string `json:"ImportMap"`
	Module     *struct {
		Path      string `json:"Path"`
		Version   string `json:"Version"`
		Dir       string `json:"Dir"`
		Main      bool   `json:"Main"`
		GoVersion string `json:"GoVersion"`
		Replace   *struct {
			Path    string `json:"Path"`
			Version string `json:"Version"`
		} `json:"Replace"`
	} `json:"Module"`
	Error *struct {
		Err string `json:"Err"`
	} `json:"Error"`
}

// goList runs go list -json with args in dir and decodes the packages.
func goList(ctx context.Context, dir string, args ...string) ([]listed, error) {
	cmd := exec.CommandContext(ctx, "go", append([]string{"list", "-e", "-json"}, args...)...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	dec := jsontext.NewDecoder(bytes.NewReader(out))
	var pkgs []listed
	for {
		var p listed
		if err := json.UnmarshalDecode(dec, &p); errors.Is(err, io.EOF) {
			return pkgs, nil
		} else if err != nil {
			return nil, fmt.Errorf("go list: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}

// LoadPackages type-checks the packages of the module in dir from their
// sources, importing their dependencies from the compiler's export data.
// A package that fails to load or type-check is a blocking base finding;
// the others are still returned.
func LoadPackages(ctx context.Context, dir string) ([]*Package, []Finding, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, nil, err
	}
	list, err := goList(ctx, root, "-export", "-deps", "./...")
	if err != nil {
		return nil, nil, err
	}
	exports := map[string]string{}
	for _, p := range list {
		if p.Export != "" {
			exports[p.ImportPath] = p.Export
		}
	}
	fset := token.NewFileSet()
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		f, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(f)
	})
	var pkgs []*Package
	var findings []Finding
	fail := func(path, msg string) {
		findings = append(findings, Finding{Check: "base", Rule: "load", Message: path + ": " + msg, Blocking: true})
	}
	for _, p := range list {
		if p.Module == nil || !p.Module.Main {
			continue
		}
		if p.Error != nil {
			fail(p.ImportPath, p.Error.Err)
			continue
		}
		if len(p.CgoFiles) > 0 {
			findings = append(findings, Finding{Check: "base", Rule: "cgo", Message: p.ImportPath + ": uses cgo, Tenon's rules skip it"})
			continue
		}
		var files []*ast.File
		var perr error
		for _, name := range p.GoFiles {
			f, err := parser.ParseFile(fset, filepath.Join(p.Dir, name), nil, parser.ParseComments|parser.SkipObjectResolution)
			if err != nil {
				perr = err
				break
			}
			files = append(files, f)
		}
		if perr != nil {
			fail(p.ImportPath, perr.Error())
			continue
		}
		info := &types.Info{
			Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
			Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
		}
		var terrs []error
		conf := types.Config{Importer: imp, Error: func(err error) { terrs = append(terrs, err) }}
		if p.Module.GoVersion != "" {
			conf.GoVersion = "go" + p.Module.GoVersion
		}
		tp, _ := conf.Check(p.ImportPath, fset, files, info)
		if len(terrs) > 0 {
			fail(p.ImportPath, terrs[0].Error())
			continue
		}
		pkgs = append(pkgs, &Package{Path: p.ImportPath, Fset: fset, Files: files, Info: info, Types: tp, Root: root})
	}
	return pkgs, findings, nil
}
