// Command tenon is the Tenon command line.
//
// Declare it in a project with the go.mod tool directive, so that the
// project pins its version and no global install is needed:
//
//	go get -tool github.com/smxgit/tenon/cmd/tenon
//	go tool tenon dev
//
// Commands:
//
//	tenon cert      install the local CA for server.tls.mode local
//	tenon dev       run the application with rebuild and browser reload
//	tenon new app   create a new application
//	tenon version   print the version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/smxgit/tenon/internal/devrun"
	"github.com/smxgit/tenon/internal/gen"
	"github.com/smxgit/tenon/internal/scaffold"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "tenon:", err)
		}
		os.Exit(2)
	}
}

const usage = `Usage: tenon <command> [arguments]

Commands:
  cert      install the local CA for server.tls.mode local
  config    print the resolved configuration and where each value comes from
  dev       run the application with rebuild and browser reload
  generate  write Bind, Validate, JSON codecs and schemas from the types
  migrate   apply, revert or list the database migrations (up, down, status)
  new app   create a new application
  openapi   print the OpenAPI document of the JSON routes
  routes    list the routes: method, pattern, access, input and output
  version   print the version

Run "tenon <command> -h" for the options of a command.
`

// run dispatches a command line. It is main without the process exit.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return flag.ErrHelp
	}
	switch args[0] {
	case "cert":
		return certCmd(ctx, args[1:], os.Stdin, stdout, stderr)
	case "dev":
		return dev(ctx, args[1:], stderr)
	case "new":
		return newCmd(ctx, args[1:], stdout, stderr)
	case "generate":
		return generateCmd(args[1:], stdout, stderr)
	case "migrate":
		return migrateCmd(ctx, args[1:], stdout, stderr)
	case "routes", "openapi", "config":
		return inspectCmd(ctx, args[0], args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, "tenon", version())
		return nil
	case "help", "-h", "-help", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	}
	fmt.Fprint(stderr, usage)
	return fmt.Errorf("unknown command %q", args[0])
}

func generateCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon generate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon generate [dir ...]\n\n"+
			"Writes zz_tenon_gen.go in each package under the directories (default .):\n"+
			"Bind and Validate methods for input structs declared with tags\n"+
			"(path, query, form, header, cookie, json, default, validate), JSON\n"+
			"codecs for the types handlers return, and their JSON Schemas for the\n"+
			"OpenAPI document. tenon dev runs it on save. Commit the generated files.\n")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	dirs := fs.Args()
	if len(dirs) == 0 {
		dirs = []string{"."}
	}
	for _, d := range dirs {
		changed, err := gen.Tree(strings.TrimSuffix(d, "/..."))
		for _, f := range changed {
			fmt.Fprintln(stdout, "wrote", f)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func dev(ctx context.Context, args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon dev", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", "localhost:8080", "address of the dev proxy, the one to open in the browser")
	pkg := fs.String("pkg", ".", "main package to build, relative to the project")
	dir := fs.String("dir", ".", "project directory (the module root)")
	tailwind := fs.String("tailwind", "", `command that rebuilds the stylesheet, such as "tailwindcss -i in.css -o static/app.css"`)
	quiet := fs.Bool("q", false, "log only errors")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon dev [options] [-- KEY=value ...]\n\n"+
			"Rebuilds and restarts the application on every change behind a stable\n"+
			"proxy, reloads the browser, and shows build errors in the page.\n"+
			"Arguments after -- are added to the application's environment.\n\nOptions:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	var env []string
	for _, kv := range fs.Args() {
		if !strings.Contains(kv, "=") {
			return fmt.Errorf("tenon dev: %q is not KEY=value", kv)
		}
		env = append(env, kv)
	}
	level := slog.LevelInfo
	if *quiet {
		level = slog.LevelError
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))
	o := devrun.Options{
		Dir: *dir, Pkg: *pkg, Addr: *addr, Env: env, Log: log,
	}
	if *tailwind != "" {
		o.Tailwind = strings.Fields(*tailwind)
	}
	return devrun.Run(ctx, o)
}

// version is the module version of this binary, as go install or the tool
// directive recorded it.
func version() string {
	info, ok := debug.ReadBuildInfo()
	if !ok || info.Main.Version == "" {
		return "(devel)"
	}
	return info.Main.Version
}

func newCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon new app", flag.ContinueOnError)
	fs.SetOutput(stderr)
	module := fs.String("module", "", "module path (default: the directory name)")
	with := fs.String("with", "", "comma-separated options: templ (templ views instead of html/template)")
	tenonRef := fs.String("tenon", "", "Tenon version to require, or a local Tenon checkout to use through a replace directive\n(default: the version of this command)")
	noDeps := fs.Bool("no-deps", false, "write the files only; skip go mod tidy and code generation")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon new app <dir> [options]\n\nCreates an application with HTML pages, a JSON API, tests and\nconfiguration per profile.\n\nOptions:\n")
		fs.PrintDefaults()
	}
	if len(args) == 0 || args[0] != "app" {
		fs.Usage()
		return errors.New(`tenon new: the only kind is "app"`)
	}
	pos, err := parseInterspersed(fs, args[1:])
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fs.Usage()
		return errors.New("tenon new app: give one directory")
	}
	o := scaffold.Options{Dir: pos[0], Module: *module}
	if o.Module == "" {
		abs, err := filepath.Abs(o.Dir)
		if err != nil {
			return err
		}
		o.Module = filepath.Base(abs)
	}
	for opt := range strings.SplitSeq(*with, ",") {
		switch strings.TrimSpace(opt) {
		case "":
		case "templ":
			o.Templ = true
		default:
			return fmt.Errorf("tenon new app: unknown --with option %q (known: templ)", opt)
		}
	}
	switch ref := *tenonRef; {
	case ref == "":
		v := version()
		if !releasable(v) {
			return fmt.Errorf("tenon new app: this tenon command has no release version (%s); "+
				"pass --tenon vX.Y.Z, or --tenon /path/to/tenon to use a local checkout", v)
		}
		o.TenonVersion = v
	case strings.HasPrefix(ref, "v") && !strings.ContainsAny(ref, `/\`):
		o.TenonVersion = ref
	default:
		abs, err := filepath.Abs(ref)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(abs, "go.mod")); err != nil {
			return fmt.Errorf("tenon new app: --tenon %s: not a version and not a module directory", ref)
		}
		o.TenonVersion, o.Replace = "v0.0.0", abs
	}

	files, err := scaffold.Write(o)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Created %s (%s):\n", o.Dir, o.Module)
	for _, f := range files {
		fmt.Fprintln(stdout, "  "+path.Join(filepath.ToSlash(o.Dir), f))
	}
	if !*noDeps {
		if err := scaffold.Finish(ctx, o, stdout); err != nil {
			return fmt.Errorf("%w\nThe files are written; fix the problem, then run the remaining steps in %s", err, o.Dir)
		}
	}
	fmt.Fprintf(stdout, "\nNext:\n  cd %s\n  go tool tenon dev\n", o.Dir)
	return nil
}

// parseInterspersed parses flags placed before, between or after the
// positional arguments, and returns the positional ones.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
}

// releasable reports a version that a go.mod can require: a tag or a
// pseudo-version, not a development build or a dirty tree.
func releasable(v string) bool {
	return strings.HasPrefix(v, "v") && !strings.Contains(v, "+")
}
