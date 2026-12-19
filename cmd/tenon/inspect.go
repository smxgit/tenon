package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"text/tabwriter"
)

// inspectCmd runs tenon routes, tenon openapi and tenon config: it runs
// the application's main package with TENON_INSPECT set, so that the
// wiring runs and describes the application without starting anything.
func inspectCmd(ctx context.Context, what string, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	profile := fs.String("profile", "", "active profiles, as TENON_PROFILE (default: the environment's, else dev)")
	raw := fs.Bool("json", false, "print JSON")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: tenon %s [options] [package]\n\n"+
			"Runs the main package (default .) in inspection mode: the wiring runs,\n"+
			"no component starts and nothing listens. Configuration is read as\n"+
			"usual, from the current directory and the environment.\n\nOptions:\n", what)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 1 {
		fs.Usage()
		return flag.ErrHelp
	}
	pkg := "."
	if fs.NArg() == 1 {
		pkg = fs.Arg(0)
	}
	out, err := runApp(ctx, "", pkg, inspectProfile(*profile, os.Getenv), "TENON_INSPECT="+what, stderr)
	if err != nil {
		return err
	}
	return printInspect(what, out, *raw, stdout)
}

// inspectProfile is the profile an inspection runs with: the flag's, else
// none when TENON_PROFILE is set (the environment's applies), else dev,
// since inspection runs on a developer's machine.
func inspectProfile(flag string, getenv func(string) string) string {
	if flag == "" && getenv("TENON_PROFILE") == "" {
		return "dev"
	}
	return flag
}

// runApp runs the main package pkg from dir ("" for the current
// directory) with an extra environment variable and returns its standard
// output.
func runApp(ctx context.Context, dir, pkg, profile, env string, stderr io.Writer) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "go", "run", pkg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env)
	if profile != "" {
		cmd.Env = append(cmd.Env, "TENON_PROFILE="+profile)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, stderr
	if err := cmd.Run(); err != nil {
		// What the migrations did before failing is still worth printing.
		return out.Bytes(), fmt.Errorf("go run %s: %w", pkg, err)
	}
	return out.Bytes(), nil
}

// migrateCmd runs tenon migrate up|down|status: the application's main
// package with TENON_MIGRATE set. In production, the application's binary
// does the same with TENON_MIGRATE in its environment.
func migrateCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon migrate", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profile := fs.String("profile", "", "active profiles, as TENON_PROFILE (default: the environment's)")
	n := fs.Int("n", 1, "number of migrations to revert (down)")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon migrate up|down|status [options] [package]\n\n"+
			"Runs the main package (default .) with TENON_MIGRATE: the wiring runs,\n"+
			"then the migrations of a.Migrations on the database of a.Database;\n"+
			"nothing else starts. A deployment runs the application's binary with\n"+
			"TENON_MIGRATE=up the same way (a Kubernetes Job, ExecStartPre...).\n\nOptions:\n")
		fs.PrintDefaults()
	}
	if len(args) == 0 || !slices.Contains([]string{"up", "down", "status"}, args[0]) {
		fs.Usage()
		return flag.ErrHelp
	}
	what := args[0]
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() > 1 || *n < 1 {
		fs.Usage()
		return flag.ErrHelp
	}
	pkg := "."
	if fs.NArg() == 1 {
		pkg = fs.Arg(0)
	}
	mode := what
	if what == "down" {
		mode = fmt.Sprintf("down:%d", *n)
	}
	out, err := runApp(ctx, "", pkg, *profile, "TENON_MIGRATE="+mode, stderr)
	if perr := printMigrations(what, out, stdout); err == nil {
		err = perr
	}
	return err
}

// printMigrations writes the migrations the application reported.
func printMigrations(what string, b []byte, stdout io.Writer) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 {
		return nil
	}
	var ms []struct {
		Version   int64  `json:"version"`
		Name      string `json:"name"`
		Applied   bool   `json:"applied"`
		AppliedAt string `json:"applied_at"`
	}
	if err := json.Unmarshal(b, &ms); err != nil {
		return fmt.Errorf("the application printed no migrations: %w", err)
	}
	switch what {
	case "up", "down":
		verb := map[string]string{"up": "applied", "down": "reverted"}[what]
		if len(ms) == 0 {
			fmt.Fprintln(stdout, "nothing to do")
		}
		for _, m := range ms {
			fmt.Fprintf(stdout, "%s %04d_%s\n", verb, m.Version, m.Name)
		}
		return nil
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "VERSION\tNAME\tAPPLIED")
	for _, m := range ms {
		fmt.Fprintf(tw, "%04d\t%s\t%s\n", m.Version, m.Name, cmp.Or(m.AppliedAt, "pending"))
	}
	return tw.Flush()
}

// printInspect writes what the application described: the OpenAPI
// document indented, routes and configuration as tables.
func printInspect(what string, b []byte, raw bool, stdout io.Writer) error {
	if raw || what == "openapi" {
		v := jsontext.Value(bytes.TrimSpace(b))
		if err := v.Indent(jsontext.WithIndent("  ")); err != nil {
			return fmt.Errorf("the application printed no JSON: %w", err)
		}
		_, err := fmt.Fprintf(stdout, "%s\n", v)
		return err
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	switch what {
	case "routes":
		var routes []struct {
			Method      string `json:"method"`
			Pattern     string `json:"pattern"`
			Access      string `json:"access"`
			Input       string `json:"input"`
			Output      string `json:"output"`
			HTML        bool   `json:"html"`
			ReflectJSON bool   `json:"reflect_json"`
		}
		if err := json.Unmarshal(b, &routes); err != nil {
			return fmt.Errorf("the application printed no routes: %w", err)
		}
		fmt.Fprintln(tw, "METHOD\tPATTERN\tACCESS\tINPUT\tOUTPUT\tNOTE")
		for _, r := range routes {
			note := ""
			switch {
			case r.HTML:
				note = "html"
			case r.ReflectJSON:
				note = "json by reflection"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.Method, r.Pattern, r.Access, dash(r.Input), dash(r.Output), note)
		}
	case "config":
		var entries []struct {
			Key    string `json:"key"`
			Value  string `json:"value"`
			Origin string `json:"origin"`
		}
		if err := json.Unmarshal(b, &entries); err != nil {
			return fmt.Errorf("the application printed no configuration: %w", err)
		}
		fmt.Fprintln(tw, "KEY\tVALUE\tORIGIN")
		for _, e := range entries {
			fmt.Fprintf(tw, "%s\t%s\t%s\n", e.Key, e.Value, e.Origin)
		}
	}
	return tw.Flush()
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
