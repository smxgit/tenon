// Package scaffold creates new Tenon projects for tenon new.
package scaffold

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"go/format"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/smxgit/tenon/internal/gen"
)

//go:embed all:files
var files embed.FS

// Options describes the project to create.
type Options struct {
	// Dir is the directory to create. It must not exist or be empty.
	Dir string
	// Module is the module path, such as example.com/shop.
	Module string
	// TenonVersion is the required version of Tenon, such as v0.2.0.
	TenonVersion string
	// Replace, if set, points the Tenon module at a local directory.
	Replace string
	// Templ uses templ views instead of html/template.
	Templ bool
	// DB is the database the application opens: "sqlite", "pg", "mysql",
	// or "" for none.
	DB string
}

type data struct {
	Options
	Name string
}

// Write creates the project files and returns their paths, relative to Dir.
func Write(o Options) ([]string, error) {
	if err := checkModule(o.Module); err != nil {
		return nil, err
	}
	if o.TenonVersion == "" {
		return nil, errors.New("scaffold: no Tenon version")
	}
	if !slices.Contains([]string{"", "sqlite", "pg", "mysql"}, o.DB) {
		return nil, fmt.Errorf("scaffold: unknown database %q (sqlite, pg, mysql)", o.DB)
	}
	if err := emptyDir(o.Dir); err != nil {
		return nil, err
	}
	d := data{Options: o, Name: path.Base(o.Module)}
	variant := "files/html"
	if o.Templ {
		variant = "files/templ"
	}
	var written []string
	bases := []string{"files/common", variant}
	if o.DB != "" {
		bases = append(bases, "files/db")
	}
	for _, base := range bases {
		err := fs.WalkDir(files, base, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			rel := outputName(strings.TrimPrefix(p, base+"/"))
			content, err := render(p, d)
			if err != nil {
				return err
			}
			dst := filepath.Join(o.Dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, content, 0o644); err != nil {
				return err
			}
			written = append(written, rel)
			return nil
		})
		if err != nil {
			return written, err
		}
	}
	// The generated Bind and Validate are committed with the project. With
	// a database starter, its dependencies are needed first: Finish
	// generates after go mod tidy.
	if o.DB != "" {
		slices.Sort(written)
		return written, nil
	}
	if changed, err := gen.Dir(o.Dir); err != nil {
		return written, err
	} else if changed {
		written = append(written, gen.FileName)
	}
	slices.Sort(written)
	return written, nil
}

// MigrationsREADME returns the README of the migrations directory that
// tenon new writes for an application called name.
func MigrationsREADME(name string) ([]byte, error) {
	return render("files/db/migrations/README.md.tmpl", data{Name: name})
}

// outputName maps a template name to the file it creates:
// "_gitignore.tmpl" becomes ".gitignore".
func outputName(rel string) string {
	rel = strings.TrimSuffix(rel, ".tmpl")
	dir, name := path.Split(rel)
	if rest, ok := strings.CutPrefix(name, "_"); ok {
		name = "." + rest
	}
	return dir + name
}

func render(name string, d any) ([]byte, error) {
	src, err := files.ReadFile(name)
	if err != nil {
		return nil, err
	}
	t, err := template.New(name).Delims("[[", "]]").Option("missingkey=error").Parse(string(src))
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := t.Execute(&buf, d); err != nil {
		return nil, err
	}
	out := buf.Bytes()
	if strings.HasSuffix(name, ".go.tmpl") {
		if out, err = format.Source(out); err != nil {
			return nil, fmt.Errorf("scaffold: %s: %w", name, err)
		}
	}
	return out, nil
}

// emptyDir creates dir, or accepts it if it exists and is empty.
func emptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return os.MkdirAll(dir, 0o755)
	case err != nil:
		return err
	case len(entries) > 0:
		return fmt.Errorf("scaffold: %s is not empty", dir)
	}
	return nil
}

// checkModule accepts module paths made of the characters the go command
// allows, without empty, "." or ".." elements.
func checkModule(m string) error {
	if m == "" {
		return errors.New("scaffold: empty module path")
	}
	for elem := range strings.SplitSeq(m, "/") {
		if elem == "" || elem == "." || elem == ".." || strings.HasPrefix(elem, ".") || strings.HasSuffix(elem, ".") {
			return fmt.Errorf("scaffold: invalid module path %q", m)
		}
		for _, r := range elem {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~", r)) {
				return fmt.Errorf("scaffold: invalid character %q in module path %q", r, m)
			}
		}
	}
	return nil
}

// Steps returns the commands that complete a written project: dependencies,
// then generated code.
func Steps(o Options) [][]string {
	var steps [][]string
	if o.Templ {
		steps = append(steps,
			[]string{"go", "get", "-tool", "github.com/a-h/templ/cmd/templ@latest"},
			[]string{"go", "tool", "templ", "generate"},
		)
	}
	steps = append(steps, []string{"go", "mod", "tidy"})
	if o.DB != "" {
		steps = append(steps, []string{"go", "tool", "tenon", "generate"})
	}
	return steps
}

// Finish runs Steps in the project directory, printing to out.
func Finish(ctx context.Context, o Options, out io.Writer) error {
	for _, args := range Steps(o) {
		fmt.Fprintf(out, "$ %s\n", strings.Join(args, " "))
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Dir = o.Dir
		cmd.Stdout, cmd.Stderr = out, out
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(args, " "), err)
		}
	}
	return nil
}

// ModuleFiles returns the files tenon add creates for the module name,
// relative to the main package: none for most modules.
func ModuleFiles(name string) (map[string][]byte, error) {
	root := "files/modules/" + name
	out := map[string][]byte{}
	err := fs.WalkDir(files, root, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == root {
			return fs.SkipAll
		}
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(files, p)
		out[strings.TrimPrefix(p, root+"/")] = b
		return err
	})
	return out, err
}
