package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/smxgit/tenon/internal/catalog"
	"github.com/smxgit/tenon/internal/jobschema"
	"github.com/smxgit/tenon/internal/scaffold"
	"github.com/smxgit/tenon/internal/sseschema"
	"github.com/smxgit/tenon/internal/textdiff"
)

// isTerminal reports whether r is an interactive terminal, where tenon add
// may ask for confirmation.
var isTerminal = func(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// goGet adds module to the application in dir, at the version of Tenon it
// requires; when Tenon is replaced by a local checkout, the starter is
// replaced by the one in that checkout.
var goGet = func(ctx context.Context, dir, module string) error {
	mod, err := readGoMod(dir)
	if err != nil {
		return err
	}
	if mod.tenonReplace != "" {
		local := filepath.Join(mod.tenonReplace, strings.TrimPrefix(module, tenonModule+"/"))
		if err := goCmd(ctx, dir, "mod", "edit", "-replace="+module+"="+local); err != nil {
			return err
		}
	}
	return goCmd(ctx, dir, "get", module+"@"+mod.tenonVersion)
}

func goCmd(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("go %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return nil
}

const tenonModule = "github.com/smxgit/tenon"

type goMod struct {
	module, tenonVersion, tenonReplace string
}

// readGoMod reads what tenon add needs from dir/go.mod: the module path,
// the required Tenon version and its local replacement, if any.
func readGoMod(dir string) (goMod, error) {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return goMod{}, fmt.Errorf("%s is not a module root: %w", dir, err)
	}
	var m goMod
	for line := range strings.SplitSeq(string(b), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			line = line[:i]
		}
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == "module" {
			m.module = f[1]
		}
		if len(f) > 0 && (f[0] == "require" || f[0] == "replace") {
			f = f[1:]
		}
		switch {
		case len(f) == 2 && f[0] == tenonModule:
			m.tenonVersion = f[1]
		case len(f) >= 3 && f[0] == tenonModule && f[1] == "=>":
			m.tenonReplace = f[2]
			if !filepath.IsAbs(m.tenonReplace) {
				m.tenonReplace = filepath.Join(dir, m.tenonReplace)
			}
		}
	}
	if m.tenonVersion == "" {
		return m, fmt.Errorf("%s/go.mod does not require %s", dir, tenonModule)
	}
	return m, nil
}

// addCmd runs tenon add: the catalog of modules, one module's sheet, or
// adding modules to the application.
func addCmd(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	list := fs.Bool("list", false, "list every module, grouped by category")
	info := fs.String("info", "", "print everything about a module: what it does, its wiring, keys and example")
	yes := fs.Bool("yes", false, "apply without asking")
	dir := fs.String("dir", ".", "the application's module root")
	pkg := fs.String("pkg", ".", "the main package, relative to --dir")
	fs.Usage = func() {
		fmt.Fprint(stderr, "Usage: tenon add [options] <module>...\n       tenon add --list\n       tenon add --info <module>\n\n"+
			"Adds modules to the application: the line in the wiring function, its\n"+
			"imports, and its configuration keys, commented, in config/application.yaml.\n"+
			"Shows the diff and asks before writing. A module is removed by deleting\n"+
			"its line.\n\nOptions:\n")
		fs.PrintDefaults()
	}
	names, err := parseInterspersed(fs, args)
	if err != nil {
		return err
	}
	switch {
	case *list:
		return addList(stdout, *dir, *pkg)
	case *info != "":
		e, err := lookupEntry(*info)
		if err != nil {
			return err
		}
		addInfo(stdout, e)
		return nil
	case len(names) == 0:
		fs.Usage()
		return flag.ErrHelp
	}
	return addModules(ctx, names, *dir, *pkg, *yes, stdin, stdout)
}

func lookupEntry(name string) (catalog.Entry, error) {
	if e, ok := catalog.Lookup(name); ok {
		return e, nil
	}
	var close []string
	for _, e := range catalog.All() {
		if strings.HasPrefix(e.Name, name) || strings.HasPrefix(name, e.Name) || distance(name, e.Name) <= 2 {
			close = append(close, e.Name)
		}
	}
	msg := fmt.Sprintf("no module %q", name)
	if len(close) > 0 {
		msg += "; did you mean " + strings.Join(close, ", ") + "?"
	}
	return catalog.Entry{}, errors.New(msg + " See tenon add --list")
}

// distance is the Levenshtein distance of a and b.
func distance(a, b string) int {
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(b)]
}

// readProject reads the files catalog.Apply looks at.

func addList(w io.Writer, dir, pkg string) error {
	var installed []string
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		if p, err := catalog.ReadProject(dir, pkg); err == nil {
			installed, _ = catalog.Installed(p, pkg)
		}
	}
	all := catalog.All()
	width := 0
	for _, e := range all {
		width = max(width, len(e.Name))
	}
	category := ""
	for _, e := range all {
		if e.Category != category {
			if category != "" {
				fmt.Fprintln(w)
			}
			category = e.Category
			fmt.Fprintln(w, category)
		}
		mark := ""
		switch {
		case e.Wiring.Kind == catalog.Core:
			mark = " (built in)"
		case slices.Contains(installed, e.Name):
			mark = " (installed)"
		}
		fmt.Fprintf(w, "  %-*s  %s%s\n", width, e.Name, e.Summary, mark)
	}
	fmt.Fprintln(w, "\nRun tenon add --info <module> for its configuration and an example.")
	return nil
}

func addInfo(w io.Writer, e catalog.Entry) {
	fmt.Fprintf(w, "%s (%s)\n\n%s\n", e.Name, e.Category, e.Summary)
	if e.Description != "" {
		fmt.Fprintf(w, "%s\n", e.Description)
	}
	if e.Module != "" {
		fmt.Fprintf(w, "\nModule: go get %s (tenon add runs it)\n", e.Module)
	}
	switch e.Wiring.Kind {
	case catalog.Core:
		fmt.Fprintln(w, "\nBuilt in: always on, configured by the keys below.")
	case catalog.ConfigOnly:
		fmt.Fprintln(w, "\nSwitched on by its configuration keys.")
	case catalog.Install:
		fmt.Fprintf(w, "\nWiring:\n\ta.Install(%s)\n", e.Wiring.Code)
	case catalog.Database:
		fmt.Fprintf(w, "\nWiring:\n\tdb := a.Database(%s)\n", e.Wiring.Code)
	case catalog.Snippet:
		fmt.Fprintf(w, "\nWiring, with your own objects:\n\t%s\n", e.Wiring.Code)
	}
	if len(e.Keys) > 0 {
		fmt.Fprintln(w, "\nConfiguration:")
		for _, k := range e.Keys {
			var flags []string
			if k.Default != "" {
				flags = append(flags, "default "+k.Default)
			}
			if k.Required {
				flags = append(flags, "required")
			}
			if k.Secret {
				flags = append(flags, "secret")
			}
			fmt.Fprintf(w, "  %s  %s", k.Path, k.Type)
			if len(flags) > 0 {
				fmt.Fprintf(w, "  (%s)", strings.Join(flags, ", "))
			}
			fmt.Fprintln(w)
			if k.Doc != "" {
				fmt.Fprintf(w, "      %s\n", strings.Join(strings.Fields(k.Doc), " "))
			}
		}
		fmt.Fprintf(w, "\nIn %s:\n\n%s", catalog.ConfigFile, e.YAML())
	}
	if e.Example != "" {
		fmt.Fprintf(w, "\nExample:\n\n%s", indent(e.Example))
	}
}

func indent(s string) string {
	var b strings.Builder
	for line := range strings.SplitSeq(strings.TrimRight(s, "\n"), "\n") {
		b.WriteString("\t" + line + "\n")
	}
	return b.String()
}

func addModules(ctx context.Context, names []string, dir, pkg string, yes bool, stdin io.Reader, w io.Writer) error {
	var entries []catalog.Entry
	required := map[string]bool{} // added only as another entry's requirement
	var add func(name string) error
	add = func(name string) error {
		if slices.ContainsFunc(entries, func(e catalog.Entry) bool { return e.Name == name }) {
			return nil
		}
		e, err := lookupEntry(name)
		if err != nil {
			return err
		}
		for _, r := range e.Requires { // added first; Apply skips those installed
			if !slices.Contains(names, r) {
				required[r] = true
			}
			if err := add(r); err != nil {
				return err
			}
		}
		entries = append(entries, e)
		return nil
	}
	for _, name := range names {
		if err := add(name); err != nil {
			return err
		}
	}
	mod, err := readGoMod(dir)
	if err != nil {
		return err
	}
	readme, err := scaffold.MigrationsREADME(path.Base(mod.module))
	if err != nil {
		return err
	}
	p, err := catalog.ReadProject(dir, pkg)
	if err != nil {
		return err
	}
	orig := catalog.Project{}
	for k, v := range p {
		orig[k] = v
	}
	var modules, after []string
	migrations := 0 // the migrations this call adds so far
	for _, e := range entries {
		if e.Wiring.Kind == catalog.Core {
			fmt.Fprintf(w, "%s is built in, nothing to add: see tenon add --info %s for its keys.\n", e.Name, e.Name)
			continue
		}
		files, err := scaffold.ModuleFiles(e.Name)
		if err != nil {
			return err
		}
		if e.Wiring.Kind == catalog.Database {
			files["migrations/README.md"] = readme
		}
		if schema, ok := map[string]map[string][]byte{"jobs": jobschema.Files(), "sse-relay": sseschema.Files()}[e.Name]; ok {
			// The files are written at the end: the versions already
			// given in this call come after those on disk.
			next, err := scaffold.NextMigration(filepath.Join(dir, pkg, "migrations"))
			if err != nil {
				return err
			}
			n, _ := strconv.Atoi(next)
			next = fmt.Sprintf("%0*d", len(next), n+migrations)
			migrations++
			table := map[string]string{"jobs": "tenon_jobs", "sse-relay": "tenon_events"}[e.Name]
			for suffix, b := range schema {
				files["migrations/"+next+"_"+table+"."+suffix] = b
			}
		}
		r, err := catalog.Apply(p, pkg, e, files)
		if err != nil {
			return err
		}
		if r.Installed {
			if !required[e.Name] {
				fmt.Fprintf(w, "%s is already installed.\n", e.Name)
			}
			continue
		}
		for _, c := range r.Changes {
			p[c.Path] = c.New
		}
		if e.Module != "" && !slices.Contains(modules, e.Module) {
			modules = append(modules, e.Module)
		}
		after = append(after, afterAdd(e, r))
	}
	var changed []string
	for name, b := range p {
		if old, ok := orig[name]; !ok || string(old) != string(b) {
			changed = append(changed, name)
		}
	}
	slices.Sort(changed)
	if len(changed) == 0 && len(modules) == 0 {
		for _, a := range after {
			fmt.Fprint(w, a)
		}
		return nil
	}
	for _, name := range changed {
		oldName := name
		if _, ok := orig[name]; !ok {
			oldName = "/dev/null"
		}
		fmt.Fprint(w, textdiff.Unified(oldName, name, orig[name], p[name]))
	}
	for _, m := range modules {
		fmt.Fprintf(w, "go get %s@%s\n", m, mod.tenonVersion)
	}
	if !yes {
		if !isTerminal(stdin) {
			return errors.New("tenon add: standard input is not a terminal: rerun with --yes to apply")
		}
		fmt.Fprint(w, "Apply? [y/N] ")
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(w, "nothing changed")
			return nil
		}
	}
	if err := getModules(ctx, dir, modules); err != nil {
		return err
	}
	for _, name := range changed {
		dst := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, p[name], 0o644); err != nil {
			return err
		}
	}
	for _, a := range after {
		fmt.Fprint(w, a)
	}
	return nil
}

// getModules runs go get for each module, restoring go.mod and go.sum when
// one fails.
func getModules(ctx context.Context, dir string, modules []string) error {
	if len(modules) == 0 {
		return nil
	}
	saved := map[string][]byte{}
	for _, name := range []string{"go.mod", "go.sum"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
			saved[name] = b
		}
	}
	for _, m := range modules {
		if err := goGet(ctx, dir, m); err != nil {
			for name, b := range saved {
				os.WriteFile(filepath.Join(dir, name), b, 0o644)
			}
			return fmt.Errorf("tenon add: %w; nothing was changed", err)
		}
	}
	return nil
}

// afterAdd is what to tell once e is added: code to paste, keys to set
// and the example.
func afterAdd(e catalog.Entry, r catalog.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\nAdded %s.\n", e.Name)
	if r.Note != "" {
		fmt.Fprintf(&b, "%s.\n", r.Note)
	}
	if e.Note != "" {
		fmt.Fprintf(&b, "%s.\n", e.Note)
	}
	if r.Snippet != "" {
		fmt.Fprintf(&b, "Add to the wiring function:\n\n\t%s\n", r.Snippet)
	}
	for _, k := range e.Keys {
		if k.Required {
			env := "TENON_" + strings.NewReplacer(".", "_", "-", "_").Replace(strings.ToUpper(k.Path))
			fmt.Fprintf(&b, "Set %s, required: in config/application-<profile>.yaml or %s.\n", k.Path, env)
		}
	}
	if e.Name == "jobs" && r.Snippet == "" {
		b.WriteString("Next: apply the migration (tenon migrate up, or on start in dev), define jobs with jobs.Define,\n" +
			"and run tenon generate so that their arguments are encoded without reflection.\n")
	}
	if e.Name == "sse-relay" && r.Snippet == "" {
		b.WriteString("Next: apply the migration (tenon migrate up, or on start in dev).\n")
	}
	if e.Example != "" {
		fmt.Fprintf(&b, "Example:\n\n%s", indent(e.Example))
	}
	return b.String()
}
