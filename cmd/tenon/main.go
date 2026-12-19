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
	"bytes"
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
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/devrun"
	"github.com/smxgit/tenon/internal/gen"
	"github.com/smxgit/tenon/internal/project"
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
  add       add a module (database, security, …) to the application, or list them
  audit     check the application before it ships: rules, vulnerabilities, secrets, licences
  build     write a minimal, reproducible binary (tenon.yaml)
  cert      install the local CA for server.tls.mode local
  ci        run the CI pipeline: checks, tests, build; on a tag, release and publish
  config    print the resolved configuration and where each value comes from
  dev       run the application with rebuild and browser reload
  doctor    check the production configuration before deployment
  gen       gen resource: add a table with its repository, API, pages and tests
  generate  write Bind, Validate, JSON codecs and schemas from the types
  keys      generate or rotate the release signing key (tenon.key, tenon.pub)
  migrate   apply, revert or list the database migrations (up, down, status)
  new app   create a new application
  openapi   print the OpenAPI document of the JSON routes
  release   build every target of tenon.yaml: archives, image, packages, manifests
  routes    list the routes: method, pattern, access, input and output
  verify    check a release's signature, sums, SBOMs and provenance, or an image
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
	case "add":
		return addCmd(ctx, args[1:], os.Stdin, stdout, stderr)
	case "audit":
		return auditCmd(ctx, args[1:], stdout, stderr)
	case "build":
		return buildCmd(ctx, args[1:], stdout, stderr)
	case "ci":
		return ciCmd(ctx, args[1:], stdout, stderr)
	case "cert":
		return certCmd(ctx, args[1:], os.Stdin, stdout, stderr)
	case "verify":
		return verifyCmd(ctx, args[1:], stdout, stderr)
	case "keys":
		return keysCmd(args[1:], stdout, stderr)
	case "doctor":
		return doctorCmd(ctx, args[1:], stdout, stderr)
	case "dev":
		return dev(ctx, args[1:], stderr)
	case "new":
		return newCmd(ctx, args[1:], stdout, stderr)
	case "generate":
		return generateCmd(args[1:], stdout, stderr)
	case "gen":
		return genCmd(args[1:], stdout, stderr)
	case "migrate":
		return migrateCmd(ctx, args[1:], stdout, stderr)
	case "release":
		return releaseCmd(ctx, args[1:], stdout, stderr)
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
		fmt.Fprint(stderr, "Usage: tenon generate [--check] [dir ...]\n\n"+
			"Writes zz_tenon_gen.go in each package under the directories (default .):\n"+
			"Bind and Validate methods for input structs declared with tags\n"+
			"(path, query, form, header, cookie, json, default, validate), JSON\n"+
			"codecs for the types handlers return, and their JSON Schemas for the\n"+
			"OpenAPI document. tenon dev runs it on save. Commit the generated files.\n"+
			"With --check, it writes nothing and fails if one is out of date.\n")
	}
	check := fs.Bool("check", false, "write nothing; fail if a generated file is out of date")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dirs := fs.Args()
	if len(dirs) == 0 {
		dirs = []string{"."}
	}
	var stale []string
	for _, d := range dirs {
		d = strings.TrimSuffix(d, "/...")
		if *check {
			files, err := gen.Check(d)
			if err != nil {
				return err
			}
			stale = append(stale, files...)
			continue
		}
		changed, err := gen.Tree(d)
		for _, f := range changed {
			fmt.Fprintln(stdout, "wrote", f)
		}
		if err != nil {
			return err
		}
	}
	for _, f := range stale {
		fmt.Fprintln(stdout, "stale", f)
	}
	if len(stale) > 0 {
		return errors.New("generated files are out of date: run go tool tenon generate and commit them")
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
	noTests := fs.Bool("no-tests", false, "do not run the affected tests after each change")
	testRace := fs.Bool("test-race", false, "run the tests with the race detector")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon dev [options] [-- KEY=value ...]\n\n"+
			"Rebuilds and restarts the application on every change behind a stable\n"+
			"proxy, reloads the browser, and shows build errors in the page. The\n"+
			"Dev UI, at /_tenon/ on the same address, shows routes, configuration,\n"+
			"migrations, modules, tests with coverage and the audit; it answers\n"+
			"only this machine. After each change that goes live, the affected\n"+
			"tests run. TENON_EDITOR sets the link that opens a file at a line,\n"+
			"such as idea://open?file={file}&line={line} (default: VS Code).\n"+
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
		Tests: !*noTests, TestRace: *testRace, Editor: os.Getenv("TENON_EDITOR"),
		Audit: func(ctx context.Context) (string, error) {
			var buf bytes.Buffer
			err := auditCmd(ctx, []string{"--offline", "--dir", *dir}, &buf, &buf)
			return buf.String(), err
		},
	}
	if *tailwind != "" {
		o.Tailwind = strings.Fields(*tailwind)
	}
	return devrun.Run(ctx, o)
}

// isHelp reports whether arg asks for help, as the flag package
// understands it.
func isHelp(arg string) bool {
	switch arg {
	case "-h", "-help", "--help", "--h":
		return true
	}
	return false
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
	db := fs.String("db", "", "the database the application opens: sqlite, pg or mysql (default: none)")
	tenonRef := fs.String("tenon", "", "Tenon version to require, or a local Tenon checkout to use through a replace directive\n(default: the version of this command)")
	noDeps := fs.Bool("no-deps", false, "write the files only; skip go mod tidy and code generation")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon new app <dir> [options]\n\nCreates an application with HTML pages, a JSON API, tests and\nconfiguration per profile.\n\nOptions:\n")
		fs.PrintDefaults()
	}
	if len(args) > 0 && isHelp(args[0]) {
		fs.Usage()
		return flag.ErrHelp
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
	o := scaffold.Options{Dir: pos[0], Module: *module, DB: *db}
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

func genCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon gen resource", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the directory of the application's main package")
	table := fs.String("table", "", "the table name (default: the snake_case plural of the name)")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: tenon gen resource <Name> <field:type>... [options]

Adds a resource to the application: the migration of its table for each
database, the entity and its repository, a JSON API under /api/<table>,
HTML pages under /<table> (html/template applications), and tests.

Types: string, text, int, float, bool, time, uuid; name:type:null makes a
field nullable (due:time:null). Every row has id, created_at and updated_at.

Example:
  tenon gen resource Article title:string body:text published:bool due:time:null

Options:
`)
		fs.PrintDefaults()
	}
	if len(args) > 0 && isHelp(args[0]) {
		fs.Usage()
		return flag.ErrHelp
	}
	if len(args) == 0 || args[0] != "resource" {
		fs.Usage()
		return errors.New(`tenon gen: the only kind is "resource"`)
	}
	pos, err := parseInterspersed(fs, args[1:])
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		fs.Usage()
		return errors.New("tenon gen resource: give a name and fields")
	}
	r := scaffold.Resource{Dir: *dir, Name: pos[0], Fields: pos[1:], Table: *table}
	files, err := scaffold.WriteResource(r)
	for _, f := range files {
		fmt.Fprintln(stdout, "  "+path.Join(filepath.ToSlash(*dir), f))
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "\nMount it in wire (main.go), after a.Database:\n\n\t%s\n\n"+
		"The migration runs at the next start with data.migrate-on-start (the dev\n"+
		"profile of tenon new), or with: go tool tenon migrate up\n", scaffold.MountLine(r.Name))
	return nil
}

func buildCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the module of the application")
	target := fs.String("target", "", "os/arch[/variant] to build for, such as linux/arm64 or linux/arm/v7\n(default: this machine)")
	out := fs.String("out", "dist", "the output directory, relative to the module")
	sizeReport := fs.Bool("size-report", false, "also print the size of each package")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: tenon build [options]

Writes a static, stripped, reproducible binary of the application to
dist/<os>_<arch>/, and checks build.max-size of tenon.yaml.

Options:
`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return fmt.Errorf("tenon build: unexpected argument %q", fs.Arg(0))
	}
	p, err := project.Load(*dir)
	if err != nil {
		return err
	}
	t := project.Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	if *target != "" {
		if t, err = project.ParseTarget(*target); err != nil {
			return err
		}
	}
	outDir := *out
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(p.Dir, outDir)
	}
	r, err := build.Binary(ctx, p, t, outDir)
	if err != nil {
		return err
	}
	shown := r.Path
	if rel, err := filepath.Rel(p.Dir, r.Path); err == nil {
		shown = rel
	}
	line := fmt.Sprintf("%s  %s", shown, project.FormatSize(r.Size))
	if p.Build.MaxSize > 0 {
		line += fmt.Sprintf("  (budget %s)", project.FormatSize(p.Build.MaxSize))
	}
	fmt.Fprintln(stdout, line)
	if *sizeReport {
		rep, err := build.SizeReport(ctx, p, t)
		if err != nil {
			return err
		}
		var total int64
		for i, ps := range rep {
			total += ps.Size
			if i < 30 {
				fmt.Fprintf(stdout, "%10s  %s\n", project.FormatSize(ps.Size), ps.Package)
			}
		}
		if len(rep) > 30 {
			fmt.Fprintf(stdout, "%10s  (%d more packages)\n", "", len(rep)-30)
		}
		fmt.Fprintf(stdout, "%10s  total, with symbols\n", project.FormatSize(total))
	}
	if p.Build.MaxSize > 0 && r.Size > p.Build.MaxSize {
		return fmt.Errorf("%s: %s > %s, the budget of build.max-size in tenon.yaml",
			shown, project.FormatSize(r.Size), project.FormatSize(p.Build.MaxSize))
	}
	return nil
}
