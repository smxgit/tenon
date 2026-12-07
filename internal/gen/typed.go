package gen

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
)

// typeCheck type-checks the package files from source, and its
// dependencies from the export data the go command writes (go list
// -export), the approach of golang.org/x/tools/go/packages with the
// standard library only. Type errors are tolerated: the generated file is
// not part of files, so code that uses what it declares does not check.
func typeCheck(fset *token.FileSet, dir string, files []*ast.File) (*types.Package, *types.Info, error) {
	exports, err := exportData(dir)
	if err != nil {
		return nil, nil, err
	}
	imp := importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := exports[path]
		if !ok || file == "" {
			return nil, fmt.Errorf("no export data for %s", path)
		}
		return os.Open(file)
	})
	info := &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
		// Instances gives the type arguments of jobs.Define calls.
		Instances: map[*ast.Ident]types.Instance{},
	}
	var errs []error
	conf := types.Config{
		Importer: imp,
		Error: func(err error) {
			if te, ok := err.(types.Error); ok && !te.Soft {
				errs = append(errs, err)
			}
		},
	}
	pkg, _ := conf.Check(files[0].Name.Name, fset, files, info)
	if pkg == nil {
		return nil, nil, errors.Join(errs...)
	}
	return pkg, info, nil
}

// exportData maps the import path of every dependency of the package in
// dir to its export data file.
func exportData(dir string) (map[string]string, error) {
	cmd := exec.Command("go", "list", "-e", "-export", "-deps", "-json=ImportPath,Export", ".")
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list in %s: %v\n%s", dir, err, stderr.Bytes())
	}
	type listed struct {
		ImportPath string
		Export     string
	}
	m := map[string]string{}
	dec := jsontext.NewDecoder(bytes.NewReader(out))
	for {
		var p listed
		if err := json.UnmarshalDecode(dec, &p); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, fmt.Errorf("go list in %s: %w", dir, err)
		}
		m[p.ImportPath] = p.Export
	}
	return m, nil
}
