package main

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"text/tabwriter"
)

// inspectCmd runs tenon routes, tenon openapi and tenon config: it runs
// the application's main package with TENON_INSPECT set, so that the
// wiring runs and describes the application without starting anything.
func inspectCmd(ctx context.Context, what string, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon "+what, flag.ContinueOnError)
	fs.SetOutput(stderr)
	profile := fs.String("profile", "", "active profiles, as TENON_PROFILE (default: the environment's)")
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
	cmd := exec.CommandContext(ctx, "go", "run", pkg)
	cmd.Env = append(os.Environ(), "TENON_INSPECT="+what)
	if *profile != "" {
		cmd.Env = append(cmd.Env, "TENON_PROFILE="+*profile)
	}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go run %s: %w", pkg, err)
	}
	return printInspect(what, out.Bytes(), *raw, stdout)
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
