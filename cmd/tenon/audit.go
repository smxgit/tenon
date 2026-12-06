package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"go/ast"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/smxgit/tenon/internal/audit"
	"github.com/smxgit/tenon/internal/project"
)

// auditChecks are the checks of tenon audit, in the order they run.
var auditChecks = []string{"base", "rules", "vulns", "assets", "secrets", "licenses", "doctor"}

// auditOptions configures runAudit.
type auditOptions struct {
	Dir string
	// Offline skips govulncheck and OSV, with a warning.
	Offline bool
	// SARIF is the path of the SARIF report, "" for none; SARIFOut also
	// receives it when set.
	SARIF    string
	SARIFOut io.Writer
	// Binary, when set, is a shipped binary or its .vulns summary: only
	// govulncheck runs, on it.
	Binary string
	// HTTP queries OSV, at OSV (default audit.OSV).
	HTTP *http.Client
	OSV  string
}

func auditCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon audit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the module of the application")
	offline := fs.Bool("offline", false, "skip the checks that need the network: govulncheck and OSV (warnings)")
	format := fs.String("format", "text", "text, or sarif: SARIF 2.1.0 on the standard output, the report on the error output")
	binary := fs.String("binary", "", "re-audit a shipped binary or its .vulns summary with govulncheck only, against the database of the project in --dir if any")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon audit [options]\n\n"+
			"Checks the application before it ships: go.mod and go.sum, Tenon's\n"+
			"security rules, known vulnerabilities (govulncheck "+audit.GovulncheckVersion+"), front-end\n"+
			"assets against OSV, committed secrets, licences and tenon doctor.\n"+
			"//tenon:allow <rule> <reason> silences a finding on its line or the next.\n\nOptions:\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return fmt.Errorf("tenon audit: unexpected argument %q", fs.Arg(0))
	}
	o := auditOptions{Dir: *dir, Offline: *offline, Binary: *binary}
	switch *format {
	case "text":
	case "sarif":
		o.SARIFOut, stdout = stdout, stderr
	default:
		return fmt.Errorf("tenon audit: --format %q: want text or sarif", *format)
	}
	if o.Binary != "" {
		return auditBinary(ctx, o, stdout)
	}
	_, err := runAudit(ctx, o, stdout)
	return err
}

// auditBinary runs govulncheck on o.Binary, with the vulnerability
// database and fail-on of the project in o.Dir, or the defaults when
// o.Dir holds no Go module.
func auditBinary(ctx context.Context, o auditOptions, w io.Writer) error {
	db, failOn := "", "reachable"
	if _, err := os.Stat(filepath.Join(o.Dir, "go.mod")); err == nil {
		p, err := project.Load(o.Dir)
		if err != nil {
			return err
		}
		db, failOn = p.Audit.VulnDB, p.Audit.FailOn
	}
	fmt.Fprintf(w, "== audit: vulns of %s\n", o.Binary)
	fs, err := audit.BinaryVulns(ctx, o.Binary, db, failOn)
	if err != nil {
		return fmt.Errorf("tenon audit: %w", err)
	}
	if err := writeSARIF(o, []string{"vulns"}, fs); err != nil {
		return err
	}
	return report(fs, w)
}

// runAudit runs every check, prints the findings to w, writes the SARIF
// report, and fails when a finding blocks.
func runAudit(ctx context.Context, o auditOptions, w io.Writer) ([]audit.Finding, error) {
	p, err := project.Load(o.Dir)
	if err != nil {
		return nil, err
	}
	if err := audit.CheckDeny(p.Audit.Deny); err != nil {
		return nil, fmt.Errorf("%s: %w", project.FileName, err)
	}
	dir := p.Dir
	var all []audit.Finding
	add := func(fs ...audit.Finding) { all = append(all, fs...) }
	note := func(format string, args ...any) { fmt.Fprintf(w, "note  "+format+"\n", args...) }
	heading := func(check string) { fmt.Fprintf(w, "== audit: %s\n", check) }
	network := func(check, hint string, err error) {
		add(audit.Finding{Check: check, Rule: "unavailable", Blocking: true,
			Message: oneLine(err.Error()) + "; without network, run with --offline" + hint})
	}

	heading("base")
	add(baseChecks(ctx, dir)...)

	heading("rules")
	pkgs, loadFindings, err := audit.LoadPackages(ctx, dir)
	if err != nil {
		return nil, err
	}
	add(loadFindings...)
	if len(pkgs) > 0 {
		var files []*ast.File
		for _, pk := range pkgs {
			files = append(files, pk.Files...)
		}
		allows, bad := audit.Allows(pkgs[0].Fset, files, append(slices.Clone(audit.RuleIDs), "secret"), pkgs[0].Root)
		add(bad...)
		add(audit.Apply(audit.Rules(pkgs), allows)...)
	}

	heading("vulns")
	if o.Offline {
		add(audit.Finding{Check: "vulns", Rule: "skipped", Message: "not checked: --offline"})
	} else if fs, err := audit.Vulns(ctx, dir, p.Audit.VulnDB, p.Audit.FailOn); err != nil {
		network("vulns", ", or set audit.vulns.db to a reachable vulnerability database", err)
	} else {
		add(fs...)
	}

	heading("assets")
	assets, err := audit.LockedAssets(ctx, dir)
	switch {
	case err != nil:
		add(audit.Finding{Check: "assets", Rule: "assets.lock", Blocking: true, Message: oneLine(err.Error())})
	case o.Offline:
		add(audit.Finding{Check: "assets", Rule: "skipped", Message: "not checked against OSV: --offline"})
	default:
		client := o.HTTP
		if client == nil {
			client = http.DefaultClient
		}
		endpoint := o.OSV
		if endpoint == "" {
			endpoint = audit.OSV
		}
		if fs, err := audit.Assets(ctx, client, endpoint, assets); err != nil {
			network("assets", "", err)
		} else {
			add(fs...)
		}
	}

	heading("secrets")
	secrets, skipped, err := audit.Secrets(ctx, dir, p.Audit.Ignore)
	if err != nil {
		add(audit.Finding{Check: "secrets", Rule: "skipped", Message: "secrets not scanned, tracked files cannot be listed: " + oneLine(err.Error())})
	} else {
		add(secrets...)
		if skipped > 0 {
			note("secrets: %d binary or large files not scanned", skipped)
		}
	}

	heading("licenses")
	lic, err := audit.Licenses(ctx, dir, p.Audit.Deny)
	if err != nil {
		add(audit.Finding{Check: "licenses", Rule: "go-list", Blocking: true, Message: oneLine(err.Error())})
	} else {
		add(lic...)
	}

	heading("doctor")
	if !importsTenon(pkgs) {
		note("doctor: not a Tenon application")
	} else {
		add(doctorFindings(ctx, dir, "./"+path.Clean(filepath.ToSlash(p.Build.Main)), w)...)
	}

	if err := writeSARIF(o, auditChecks, all); err != nil {
		return all, err
	}
	return all, report(all, w)
}

// baseChecks runs go mod verify and checks that go.mod and go.sum are
// complete.
func baseChecks(ctx context.Context, dir string) []audit.Finding {
	var out []audit.Finding
	for _, c := range []struct {
		args []string
		hint string
	}{
		{[]string{"mod", "verify"}, "a module in the cache differs from what go.sum records"},
		{[]string{"list", "-mod=readonly", "-deps", "./..."}, "go.mod or go.sum is incomplete: run go mod tidy"},
	} {
		cmd := exec.CommandContext(ctx, "go", c.args...)
		cmd.Dir = dir
		var stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = io.Discard, &stderr
		if err := cmd.Run(); err != nil {
			out = append(out, audit.Finding{Check: "base", Rule: "go-" + c.args[0], Blocking: true,
				Message: fmt.Sprintf("go %s: %s (%s)", strings.Join(c.args, " "), c.hint, oneLine(stderr.String()))})
		}
	}
	return out
}

// importsTenon reports whether a package of the module imports Tenon.
func importsTenon(pkgs []*audit.Package) bool {
	for _, p := range pkgs {
		for _, imp := range p.Types.Imports() {
			if imp.Path() == "github.com/smxgit/tenon" {
				return true
			}
		}
	}
	return false
}

// doctorFindings runs tenon doctor with the prod profile: its failures
// block, its warnings warn, its notes are printed.
func doctorFindings(ctx context.Context, dir, pkg string, w io.Writer) []audit.Finding {
	var out, stderr bytes.Buffer
	if _, err := doctor(ctx, dir, pkg, "prod", &out, &stderr); err != nil {
		return []audit.Finding{{Check: "doctor", Rule: "doctor", Blocking: true,
			Message: oneLine(err.Error() + ": " + lastLines(stderr.String(), 3))}}
	}
	var fs []audit.Finding
	for line := range strings.Lines(out.String()) {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "FAIL  "):
			fs = append(fs, audit.Finding{Check: "doctor", Rule: "doctor", Blocking: true, Message: line[6:]})
		case strings.HasPrefix(line, "warn  "):
			fs = append(fs, audit.Finding{Check: "doctor", Rule: "doctor", Message: line[6:]})
		case strings.HasPrefix(line, "info  "):
			fmt.Fprintf(w, "note  doctor: %s\n", line[6:])
		}
	}
	return fs
}

func writeSARIF(o auditOptions, checks []string, fs []audit.Finding) error {
	var b bytes.Buffer
	if err := audit.SARIF(&b, checks, fs, version()); err != nil {
		return err
	}
	if o.SARIFOut != nil {
		if _, err := o.SARIFOut.Write(b.Bytes()); err != nil {
			return err
		}
	}
	if o.SARIF == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(o.SARIF), 0o755); err != nil {
		return err
	}
	return os.WriteFile(o.SARIF, b.Bytes(), 0o644)
}

// report prints the findings, exceptions last, and fails when one blocks.
func report(fs []audit.Finding, w io.Writer) error {
	line := func(level string, f audit.Finding, tail string) {
		place := ""
		if f.File != "" {
			place = f.File
			if f.Line > 0 {
				place += fmt.Sprintf(":%d", f.Line)
			}
			place += "  "
		}
		fmt.Fprintf(w, "%-6s%-10s%s%s  %s\n", level, f.Check, place, f.Rule, tail)
	}
	blocking, warnings, allowed := 0, 0, 0
	for _, f := range fs {
		switch {
		case f.Allowed != "":
			allowed++
		case f.Blocking:
			blocking++
			line("FAIL", f, f.Message)
		default:
			warnings++
			line("warn", f, f.Message)
		}
	}
	if allowed > 0 {
		fmt.Fprintln(w, "Exceptions:")
		for _, f := range fs {
			if f.Allowed != "" {
				line("", f, f.Allowed)
			}
		}
	}
	fmt.Fprintf(w, "audit: %d blocking, %d warnings, %d exceptions\n", blocking, warnings, allowed)
	if blocking > 0 {
		return fmt.Errorf("audit: %d blocking findings", blocking)
	}
	return nil
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, "\n", " ; ")), " ")
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
