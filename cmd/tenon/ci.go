package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/smxgit/tenon/internal/build"
	"github.com/smxgit/tenon/internal/ci"
	"github.com/smxgit/tenon/internal/forge"
	"github.com/smxgit/tenon/internal/gen"
	"github.com/smxgit/tenon/internal/oci"
	"github.com/smxgit/tenon/internal/project"
)

func ciCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) > 0 && args[0] == "init" {
		return ciInitCmd(args[1:], stdout, stderr)
	}
	fs := flag.NewFlagSet("tenon ci", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", ".", "the module of the application")
	out := fs.String("out", "dist", "the output directory, relative to the module")
	skipTests := fs.Bool("skip-tests", false, "skip go test")
	offline := fs.Bool("offline", false, "audit without network: govulncheck and OSV become warnings")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: tenon ci [options]

Runs the pipeline, the same in CI and on this machine, stopping at the
first failure:
  1. tenon generate --check
  2. go vet ./...
  3. go test -race with a cover profile; JUnit and Cobertura reports in
     dist/reports (-race only with cgo and a C compiler)
  4. tenon audit, its SARIF report in <out>/reports/audit.sarif
  5. tenon build for each target of tenon.yaml, with build.max-size
  6. on a tag in CI: tenon release, push the image, and publish the
     release on GitHub, GitLab or Forgejo/Gitea; elsewhere dist/ only.

Detected: GitHub Actions, GitLab CI, Forgejo and Gitea Actions (publish);
Bitbucket, Azure Pipelines, Jenkins, CircleCI, Woodpecker (dist/ only).
"tenon ci init --platform <name>" writes the CI file of a platform.

Options:
`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return fmt.Errorf("tenon ci: unexpected argument %q", fs.Arg(0))
	}
	return runCI(ctx, ciOptions{Dir: *dir, Out: *out, SkipTests: *skipTests, Offline: *offline, Env: ci.Detect(os.Getenv)}, stdout, stderr)
}

// ciOptions are the options of tenon ci.
type ciOptions struct {
	Dir, Out  string
	SkipTests bool
	// Offline audits without network: govulncheck and OSV are skipped.
	Offline bool
	Env     ci.Env
	HTTP    *http.Client // nil means http.DefaultClient
}

// runCI runs the steps of tenon ci.
func runCI(ctx context.Context, o ciOptions, stdout, stderr io.Writer) error {
	// Taken first: the project's code runs in the next steps.
	keyText := takeSigningKey()
	p, err := project.Load(o.Dir)
	if err != nil {
		return err
	}
	step := func(name string) { fmt.Fprintf(stdout, "== %s\n", name) }
	outDir := o.Out
	if !filepath.IsAbs(outDir) {
		outDir = filepath.Join(p.Dir, outDir)
	}
	if o.Env.Scheduled {
		fmt.Fprintf(stdout, "tenon ci on %s, scheduled\n", o.Env.Platform)
		return scheduledAudit(ctx, p.Dir, o.Offline, filepath.Join(outDir, "reports", "audit.sarif"), stdout)
	}
	switch e := o.Env; {
	case e.Platform != "" && e.Tag != "":
		fmt.Fprintf(stdout, "tenon ci on %s, tag %s\n", e.Platform, e.Tag)
	case e.Platform != "":
		fmt.Fprintf(stdout, "tenon ci on %s, branch %s\n", e.Platform, e.Branch)
	}

	step("generate --check")
	stale, err := gen.Check(p.Dir)
	if err != nil {
		return err
	}
	if len(stale) > 0 {
		for _, f := range stale {
			fmt.Fprintln(stdout, "stale", f)
		}
		return errors.New("generated files are out of date: run go tool tenon generate and commit them")
	}

	step("go vet")
	vet := exec.CommandContext(ctx, "go", "vet", "./...")
	vet.Dir, vet.Stdout, vet.Stderr = p.Dir, stdout, stderr
	if err := vet.Run(); err != nil {
		return fmt.Errorf("go vet: %w", err)
	}

	if err := build.Prepare(p, outDir); err != nil {
		return err
	}
	reports := filepath.Join(outDir, "reports")
	if !o.SkipTests {
		step("go test")
		race := ci.RaceAvailable(ctx, p.Dir)
		if !race {
			fmt.Fprintln(stdout, "note: cgo is disabled or no C compiler was found: tests run without -race")
		}
		failed, err := ci.Test(ctx, ci.TestOptions{Dir: p.Dir, Module: p.Module, Reports: reports, Race: race, Stdout: stdout, Stderr: stderr})
		if err != nil {
			return err
		}
		if len(failed) > 0 {
			rel, _ := filepath.Rel(p.Dir, filepath.Join(reports, "junit.xml"))
			return fmt.Errorf("tests failed in %s (report: %s)", strings.Join(failed, ", "), rel)
		}
	}

	step("audit")
	if _, err := runAudit(ctx, auditOptions{Dir: p.Dir, Offline: o.Offline, SARIF: filepath.Join(reports, "audit.sarif")}, stdout); err != nil {
		return err
	}

	_, statErr := os.Stat(filepath.Join(p.Dir, project.FileName))
	if o.Env.Tag == "" || statErr != nil {
		if o.Env.Tag != "" {
			fmt.Fprintf(stdout, "no %s: tag %s is not released\n", project.FileName, o.Env.Tag)
		}
		step("build")
		bins, err := buildAll(ctx, p, outDir)
		if err != nil {
			return err
		}
		var over []string
		for _, r := range bins {
			rel, _ := filepath.Rel(p.Dir, r.Path)
			line := fmt.Sprintf("%s  %s", rel, project.FormatSize(r.Size))
			if p.Build.MaxSize > 0 {
				line += fmt.Sprintf("  (budget %s)", project.FormatSize(p.Build.MaxSize))
				if r.Size > p.Build.MaxSize {
					over = append(over, rel)
				}
			}
			fmt.Fprintln(stdout, line)
		}
		if len(over) > 0 {
			return fmt.Errorf("%s over build.max-size (%s) in %s", strings.Join(over, ", "), project.FormatSize(p.Build.MaxSize), project.FileName)
		}
		return nil
	}

	step("release " + o.Env.Tag)
	// tenon release empties the output directory: keep the reports.
	saved, err := readTree(reports)
	if err != nil {
		return err
	}
	res, err := runRelease(ctx, releaseOptions{
		Dir: p.Dir, Out: outDir, ReleaseURL: ciReleaseURL(p, o.Env), Version: o.Env.Tag,
		Push: p.Build.Outputs.Image != nil, PushClient: ciPushClient(o.Env),
		SkipAudit: "ran in the audit step", Offline: o.Offline, Env: o.Env, KeyText: keyText,
	}, stdout, stderr)
	if werr := writeTree(reports, saved); err == nil {
		err = werr
	}
	if err != nil {
		return err
	}
	pub, err := forge.For(o.Env, p.Name, o.HTTP)
	if err != nil {
		return err
	}
	if pub == nil {
		why := "no forge to publish to"
		if o.Env.Platform == "github" || o.Env.Platform == "gitlab" || o.Env.Platform == "forgejo" {
			why = "no token to publish with (" + tokenName(o.Env.Platform) + ")"
		}
		fmt.Fprintf(stdout, "dist/ only: %s\n", why)
		return nil
	}
	step("publish")
	urls, err := pub.Publish(ctx, forge.Release{
		Tag: o.Env.Tag, Name: o.Env.Tag, Files: res.Assets, Prerelease: strings.Contains(o.Env.Tag, "-"),
	})
	if err != nil {
		return err
	}
	for _, u := range urls {
		fmt.Fprintln(stdout, u)
	}
	return nil
}

func tokenName(platform string) string {
	switch platform {
	case "github":
		return "GITHUB_TOKEN"
	case "gitlab":
		return "CI_JOB_TOKEN"
	}
	return "the RELEASE_TOKEN secret"
}

// ciReleaseURL is where the forge serves the release files, for the
// installer manifests, when tenon.yaml does not say.
func ciReleaseURL(p *project.Project, e ci.Env) string {
	if p.ReleaseURL != "" {
		return ""
	}
	switch e.Platform {
	case "github", "forgejo":
		if e.ServerURL != "" && e.Repository != "" {
			return strings.TrimSuffix(e.ServerURL, "/") + "/" + e.Repository + "/releases/download/{{version}}"
		}
	case "gitlab":
		if e.APIURL != "" && e.ProjectID != "" {
			return strings.TrimSuffix(e.APIURL, "/") + "/projects/" + e.ProjectID + "/packages/generic/" + p.Name + "/{{version}}"
		}
	}
	return ""
}

// ciPushClient gives the forge's registry credentials to the push client
// of that registry only, unless OCI_USERNAME is set.
func ciPushClient(e ci.Env) func(string) *oci.Client {
	return func(registry string) *oci.Client {
		c := oci.NewPushClient(registry)
		if os.Getenv("OCI_USERNAME") == "" && e.Registry != "" && registry == e.Registry && e.RegistryUser != "" {
			c.Username, c.Password = e.RegistryUser, e.RegistryPassword
		}
		return c
	}
}

// readTree reads the files under dir, which may not exist.
func readTree(dir string) (map[string][]byte, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == dir {
			return fs.SkipAll
		}
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		files[p] = b
		return err
	})
	return files, err
}

func writeTree(dir string, files map[string][]byte) error {
	for p, b := range files {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func ciInitCmd(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("tenon ci init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	platform := fs.String("platform", "", "the CI platform: "+strings.Join(ci.Platforms, ", "))
	dir := fs.String("dir", ".", "the project")
	fs.Usage = func() {
		fmt.Fprint(stderr, `Usage: tenon ci init --platform <name> [--dir dir]

Writes the CI file of a platform, which runs go tool tenon ci with the
full history and tags, and caches the Go caches. An existing file is
kept: remove it first to write it again.

Options:
`)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *platform == "" || fs.NArg() > 0 {
		fs.Usage()
		return errors.New("tenon ci init: --platform is required")
	}
	name, content, err := ci.InitFile(*platform)
	if err != nil {
		return err
	}
	path := filepath.Join(*dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if strings.HasSuffix(name, ".sh") {
		mode = 0o755
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%s exists: remove it to write it again", path)
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	fmt.Fprintln(stdout, "wrote", path)
	return nil
}

// scheduledAudit audits the latest v* tag of the repository holding dir:
// the release people run, against today's vulnerabilities. The tag is
// checked out in a temporary worktree, and the audit runs in the same
// subdirectory of it as dir. Without a v* tag, dir itself is audited.
func scheduledAudit(ctx context.Context, dir string, offline bool, sarif string, stdout io.Writer) error {
	gitOut := func(dir string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		b, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
		}
		return strings.TrimSpace(string(b)), nil
	}
	tags, err := gitOut(dir, "tag", "--list", "v*")
	if err != nil {
		return err
	}
	tag := latestRelease(strings.Fields(tags))
	auditDir := dir
	if tag == "" {
		fmt.Fprintln(stdout, "scheduled: no v* tag, audit of the checkout")
	} else {
		top, err := gitOut(dir, "rev-parse", "--show-toplevel")
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(realPath(top), realPath(dir))
		if err != nil {
			return err
		}
		tmp, err := os.MkdirTemp("", "tenon-audit-")
		if err != nil {
			return err
		}
		wt := filepath.Join(tmp, "tree")
		if _, err := gitOut(dir, "worktree", "add", "--detach", "--quiet", wt, tag); err != nil {
			os.RemoveAll(tmp)
			return err
		}
		defer func() {
			gitOut(dir, "worktree", "remove", "--force", wt)
			os.RemoveAll(tmp)
		}()
		auditDir = filepath.Join(wt, rel)
		fmt.Fprintf(stdout, "scheduled: audit of %s\n", tag)
	}
	_, err = runAudit(ctx, auditOptions{Dir: auditDir, Offline: offline, SARIF: sarif}, stdout)
	return err
}

// latestRelease is the highest release of tags by semantic version
// precedence, or the highest pre-release when there is no release: the
// version people run. Tags that are
// not vMAJOR.MINOR.PATCH[-PRERELEASE] are skipped, as go stamps no other
// version into a binary. "" when none is left.
func latestRelease(tags []string) string {
	best := ""
	var bestV semver
	for _, t := range tags {
		v, ok := parseSemver(t)
		// A pre-release comes after no release, whatever its version.
		if ok && (best == "" || len(v.pre) == 0 && len(bestV.pre) > 0 ||
			(len(v.pre) == 0) == (len(bestV.pre) == 0) && v.compare(bestV) > 0) {
			best, bestV = t, v
		}
	}
	return best
}

// semver is a version vMAJOR.MINOR.PATCH[-PRERELEASE].
type semver struct {
	core [3]int
	pre  []string
}

func parseSemver(s string) (semver, bool) {
	var v semver
	s, ok := strings.CutPrefix(s, "v")
	if !ok || strings.Contains(s, "+") {
		return v, false
	}
	core, pre, hasPre := strings.Cut(s, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, ok := semverNumber(p)
		if !ok {
			return v, false
		}
		v.core[i] = n
	}
	if hasPre {
		v.pre = strings.Split(pre, ".")
		for _, id := range v.pre {
			if id == "" || strings.Trim(id, "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-") != "" {
				return v, false
			}
		}
	}
	return v, true
}

// semverNumber reads a numeric identifier: digits, no leading zero.
func semverNumber(s string) (int, bool) {
	if s == "" || len(s) > 9 || (len(s) > 1 && s[0] == '0') || strings.Trim(s, "0123456789") != "" {
		return 0, false
	}
	n, _ := strconv.Atoi(s)
	return n, true
}

// compare orders by semantic version precedence.
func (v semver) compare(w semver) int {
	if c := slices.Compare(v.core[:], w.core[:]); c != 0 {
		return c
	}
	switch {
	case len(v.pre) == 0 && len(w.pre) == 0:
		return 0
	case len(v.pre) == 0:
		return 1
	case len(w.pre) == 0:
		return -1
	}
	for i := range min(len(v.pre), len(w.pre)) {
		a, aNum := semverNumber(v.pre[i])
		b, bNum := semverNumber(w.pre[i])
		var c int
		switch {
		case aNum && bNum:
			c = cmp.Compare(a, b)
		case aNum:
			c = -1
		case bNum:
			c = 1
		default:
			c = strings.Compare(v.pre[i], w.pre[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(v.pre), len(w.pre))
}
