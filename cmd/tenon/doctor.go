package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	goversion "go/version"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/smxgit/tenon/internal/catalog"
)

// doctorReport is what TENON_INSPECT=doctor prints.
type doctorReport struct {
	Profiles       []string `json:"profiles"`
	Missing        []string `json:"missing"`
	TLSMode        string   `json:"tls_mode"`
	TrustedProxies int      `json:"trusted_proxies"`
	CSRFOff        bool     `json:"csrf_off"`
	LogLevel       string   `json:"log_level"`
	// Unknown are the keys and TENON_ variables no Bind consumed.
	Unknown []unknownKey `json:"unknown"`
}

// unknownKey is a key (or variable) of the configuration the application
// does not read.
type unknownKey struct {
	Key    string `json:"key"`
	Var    string `json:"var"`
	Origin string `json:"origin"`
}

// message is the error the application gives for it at startup.
func (u unknownKey) message() string {
	if u.Var != "" {
		return u.Origin + ": no configuration key matches this variable"
	}
	return u.Origin + ": unknown key " + u.Key
}

// owners returns the modules, not built in, that read the key: it is
// there because the module was removed, or never added.
func (u unknownKey) owners() []string {
	var out []string
	for _, e := range catalog.All() {
		if e.Wiring.Kind == catalog.Core {
			continue
		}
		if slices.ContainsFunc(e.Keys, func(k catalog.Key) bool { return u.matches(k.Path) }) {
			out = append(out, e.Name)
		}
	}
	return out
}

func (u unknownKey) matches(path string) bool {
	if u.Var != "" {
		env := "TENON_" + strings.NewReplacer(".", "_", "-", "_").Replace(strings.ToUpper(path))
		return u.Var == env || strings.HasPrefix(u.Var, env+"_")
	}
	return u.Key == path || strings.HasPrefix(u.Key, path+".") || strings.HasPrefix(path, u.Key+".")
}

// orList joins names as "a, b or c".
func orList(names []string) string {
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}

// doctorCmd runs tenon doctor: the Go version, then the configuration of
// a profile (default prod) as the application resolves it.
func doctorCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profile := fs.String("profile", "prod", "active profiles, as TENON_PROFILE")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon doctor [options] [package]\n\n"+
			"Checks a configuration before deployment: the Go version against go.mod,\n"+
			"then the main package (default .) in inspection mode with the profile:\n"+
			"TLS, trusted proxies, CSRF, log level. Required values that are not set\n"+
			"are listed as provided at deploy time.\n\nOptions:\n")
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
	failed, err := doctor(ctx, "", pkg, *profile, stdout, stderr)
	if err != nil {
		return err
	}
	if failed {
		return errors.New("doctor: the configuration is not ready for deployment")
	}
	return nil
}

// doctor prints its checks to w and reports whether one failed; dir is
// the module ("" for the current directory).
func doctor(ctx context.Context, dir, pkg, profile string, w, stderr io.Writer) (bool, error) {
	failed, err := checkGo(ctx, dir, w)
	if err != nil {
		return false, err
	}
	out, err := runApp(ctx, dir, pkg, profile, "TENON_INSPECT=doctor", stderr)
	if err != nil {
		return false, err
	}
	var r doctorReport
	if err := json.Unmarshal(bytes.TrimSpace(out), &r); err != nil {
		return false, fmt.Errorf("doctor: unexpected output from the application: %w", err)
	}
	return checkDoctor(r, w) || failed, nil
}

// checkGo compares the Go version with the go line of go.mod.
func checkGo(ctx context.Context, dir string, w io.Writer) (bool, error) {
	cmd := exec.CommandContext(ctx, "go", "env", "GOVERSION", "GOMOD")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return false, fmt.Errorf("go env: %w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) != 2 || lines[1] == "" || lines[1] == os.DevNull {
		return false, errors.New("doctor: not in a Go module")
	}
	goVersion, want := lines[0], ""
	mod, err := os.ReadFile(lines[1])
	if err != nil {
		return false, err
	}
	sc := bufio.NewScanner(bytes.NewReader(mod))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "go "); ok {
			want = strings.TrimSpace(v)
		}
	}
	if want != "" && goversion.Compare(goVersion, "go"+want) < 0 {
		fmt.Fprintf(w, "FAIL  %s is older than go %s in go.mod\n", goVersion, want)
		return true, nil
	}
	fmt.Fprintf(w, "ok    %s (go.mod: go %s)\n", strings.Replace(goVersion, "go", "go ", 1), want)
	return false, nil
}

// checkDoctor prints the checks of a report and reports whether one failed.
func checkDoctor(r doctorReport, w io.Writer) bool {
	failed := false
	fail := func(format string, args ...any) {
		fmt.Fprintf(w, "FAIL  "+format+"\n", args...)
		failed = true
	}
	ok := func(format string, args ...any) { fmt.Fprintf(w, "ok    "+format+"\n", args...) }
	if slices.Contains(r.Profiles, "dev") {
		fail("profile dev is active: plain HTTP on localhost, .env files and cookies without Secure")
	} else {
		ok("profiles %s", strings.Join(r.Profiles, ","))
	}
	switch r.TLSMode {
	case "":
		fail("server.tls.mode is not set: the application refuses to start; set files or acme, or off behind a TLS proxy")
	case "local":
		fail("server.tls.mode local: certificates of the development CA, which other machines do not trust")
	case "off":
		if r.TrustedProxies == 0 {
			fail("server.tls.mode off without server.trusted-proxies: the application refuses to start, it cannot tell the proxy from a client")
		} else {
			ok("server.tls.mode off, %d trusted proxies", r.TrustedProxies)
		}
	default:
		ok("server.tls.mode %s", r.TLSMode)
	}
	if r.CSRFOff {
		fail("security.csrf.off is true: forms and htmx requests are not protected against cross-site requests")
	} else {
		ok("CSRF protection on")
	}
	if r.LogLevel == "debug" {
		fmt.Fprintln(w, "warn  log.level debug: logs may hold request details; use info in production")
	}
	for _, u := range r.Unknown {
		switch owners := u.owners(); len(owners) {
		case 0:
			fail("%s", u.message())
		case 1:
			fail("%s: it belongs to %s, which is not installed (tenon add %s)", u.message(), owners[0], owners[0])
		default:
			fail("%s: it belongs to %s, none of which is installed (tenon add %s)", u.message(), orList(owners), orList(owners))
		}
	}
	if len(r.Missing) > 0 {
		fmt.Fprintf(w, "info  provided at deploy time: %s\n", strings.Join(r.Missing, ", "))
	}
	return failed
}
