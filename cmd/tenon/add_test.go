package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// newApp writes an application without database that uses this checkout.
func newApp(t *testing.T, deps bool) string {
	t.Helper()
	repo, _ := filepath.Abs("../..")
	dir := filepath.Join(t.TempDir(), "shop")
	args := []string{"new", "app", dir, "--tenon", repo, "--module", "example.com/shop"}
	if !deps {
		args = append(args, "--no-deps")
	}
	if _, errOut, err := runCLI(t, args...); err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	return dir
}

func runAdd(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := addCmd(context.Background(), args, strings.NewReader(stdin), &out, &out)
	return out.String(), err
}

// asTerminal makes addCmd take any reader for a terminal.
func asTerminal(t *testing.T) {
	old := isTerminal
	isTerminal = func(io.Reader) bool { return true }
	t.Cleanup(func() { isTerminal = old })
}

// noGoGet records the go get calls instead of running them.
func noGoGet(t *testing.T, err error) *[]string {
	var calls []string
	old := goGet
	goGet = func(_ context.Context, dir, module string) error {
		calls = append(calls, module)
		return err
	}
	t.Cleanup(func() { goGet = old })
	return &calls
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := os.ReadFile(p)
			files[p] = string(b)
		}
		return nil
	})
	return files
}

func sameFiles(t *testing.T, before map[string]string, dir string) {
	t.Helper()
	after := snapshot(t, dir)
	if len(after) != len(before) {
		t.Fatalf("files added or removed: %d → %d", len(before), len(after))
	}
	for p, b := range before {
		if after[p] != b {
			t.Fatalf("%s changed", p)
		}
	}
}

func TestAddList(t *testing.T) {
	out, err := runAdd(t, "", "--list", "--dir", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"database", "  sqlite ", "log", "(built in)"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestAddInfo(t *testing.T) {
	out, err := runAdd(t, "", "--info", "sqlite")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"datasource.url", "required", "secret", "sqlite.Driver()", "go get github.com/smxgit/tenon/starters/sqlite"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

func TestAddUnknown(t *testing.T) {
	_, err := runAdd(t, "", "--yes", "sqlit")
	if err == nil || !strings.Contains(err.Error(), "sqlite") || !strings.Contains(err.Error(), "tenon add --list") {
		t.Errorf("err = %v", err)
	}
}

func TestAddRefusesWithoutTerminal(t *testing.T) {
	dir := newApp(t, false)
	calls := noGoGet(t, nil)
	before := snapshot(t, dir)
	_, err := runAdd(t, "y\n", "--dir", dir, "pg")
	if err == nil || !strings.Contains(err.Error(), "rerun with --yes") {
		t.Errorf("err = %v", err)
	}
	sameFiles(t, before, dir)
	if len(*calls) != 0 {
		t.Errorf("go get ran: %v", *calls)
	}
}

func TestAddNoAnswer(t *testing.T) {
	dir := newApp(t, false)
	asTerminal(t)
	calls := noGoGet(t, nil)
	before := snapshot(t, dir)
	out, err := runAdd(t, "n\n", "--dir", dir, "pg")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "+++ main.go") || !strings.Contains(out, "Apply? [y/N]") || !strings.Contains(out, "nothing changed") {
		t.Errorf("output:\n%s", out)
	}
	sameFiles(t, before, dir)
	if len(*calls) != 0 {
		t.Errorf("go get ran: %v", *calls)
	}
}

func TestAddGoGetFailsWritesNothing(t *testing.T) {
	dir := newApp(t, false)
	noGoGet(t, errors.New("network down"))
	before := snapshot(t, dir)
	_, err := runAdd(t, "", "--yes", "--dir", dir, "pg")
	if err == nil || !strings.Contains(err.Error(), "network down") {
		t.Errorf("err = %v", err)
	}
	sameFiles(t, before, dir)
}

func TestAddYesWritesAndBuilds(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	dir := newApp(t, true)
	out, err := runAdd(t, "", "--yes", "--dir", dir, "sqlite")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"+++ main.go", "+\tdb := a.Database(sqlite.Driver())", "+++ migrations/README.md", "datasource.url"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, args := range [][]string{{"build", "./..."}, {"vet", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, b)
		}
	}
	list, err := runAdd(t, "", "--list", "--dir", dir)
	if err != nil || !strings.Contains(list, "sqlite") || !strings.Contains(list, "(installed)") {
		t.Errorf("list: %v\n%s", err, list)
	}
	again, err := runAdd(t, "", "--yes", "--dir", dir, "sqlite")
	if err != nil || !strings.Contains(again, "already installed") {
		t.Errorf("second add: %v\n%s", err, again)
	}
}

func TestAddMail(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	dir := newApp(t, true)
	out, err := runAdd(t, "", "--yes", "--dir", dir, "mail")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"+\ta.Install(mail.Module(mailFiles))", "+//go:embed mail", "+var mailFiles embed.FS",
		"+++ mail/welcome.html", "+++ mail/welcome.sample.json", "+#     host:"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, args := range [][]string{{"build", "./..."}, {"vet", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, b)
		}
	}
	// The application starts with the dev profile, under tenon dev or with
	// an SMTP host: here with a host, and the welcome template renders.
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TENON_PROFILE=dev", "TENON_INSPECT=routes", "TENON_MAIL_FROM=shop@example.com", "TENON_MAIL_SMTP_HOST=localhost")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go run: %v\n%s", err, b)
	}
}

func TestAddJobs(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	repo, _ := filepath.Abs("../..")
	dir := filepath.Join(t.TempDir(), "shop")
	if _, errOut, err := runCLI(t, "new", "app", dir, "--tenon", repo, "--module", "example.com/shop", "--db", "sqlite"); err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	out, err := runAdd(t, "", "--yes", "--dir", dir, "jobs")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"+\ta.Install(jobs.Module(db))", "+++ migrations/0001_tenon_jobs.sqlite.up.sql",
		"+++ migrations/0001_tenon_jobs.pg.up.sql", "+++ migrations/0001_tenon_jobs.mysql.up.sql", "+++ migrations/0001_tenon_jobs.down.sql",
		"tenon generate"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, args := range [][]string{{"build", "./..."}, {"vet", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, b)
		}
	}
	cmd := exec.Command("go", "run", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TENON_PROFILE=dev", "TENON_INSPECT=routes")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go run: %v\n%s", err, b)
	}
	noDB := newApp(t, false)
	if out, err := runAdd(t, "", "--yes", "--dir", noDB, "jobs"); err == nil || !strings.Contains(out+err.Error(), "add a database first") {
		t.Errorf("without a database: %v\n%s", err, out)
	}
}

func TestAddFiles(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	dir := newApp(t, true)
	out, err := runAdd(t, "", "--yes", "--dir", dir, "files")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"+\ta.Install(files.Module())", "+++ .gitignore", "+/data/files/", "mount a volume on files.dir"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	ignore, _ := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if strings.Count(string(ignore), "/data/files/") != 1 {
		t.Errorf(".gitignore:\n%s", ignore)
	}
	out, err = runAdd(t, "", "--yes", "--dir", dir, "files")
	if err != nil || !strings.Contains(out, "already installed") {
		t.Errorf("second add: %v\n%s", err, out)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(again) != string(ignore) {
		t.Errorf(".gitignore changed:\n%s", again)
	}
	for _, args := range [][]string{{"build", "./..."}, {"vet", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, b)
		}
	}
}

func TestAddSSE(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	dir := newApp(t, true)
	out, err := runAdd(t, "", "--yes", "--dir", dir, "sse")
	if err != nil || !strings.Contains(out, "+\ta.Install(sse.Module())") {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, args := range [][]string{{"build", "./..."}, {"vet", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, b)
		}
	}
}

func TestAddSSERelay(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	repo, _ := filepath.Abs("../..")
	dir := filepath.Join(t.TempDir(), "shop")
	if _, errOut, err := runCLI(t, "new", "app", dir, "--tenon", repo, "--module", "example.com/shop", "--db", "sqlite"); err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	out, err := runAdd(t, "", "--yes", "--dir", dir, "sse-relay")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"+\ta.Install(sse.Module())", "+\ta.Install(sse.Relay(db))",
		"+++ migrations/0001_tenon_events.sqlite.up.sql", "+++ migrations/0001_tenon_events.pg.up.sql",
		"+++ migrations/0001_tenon_events.mysql.up.sql", "+++ migrations/0001_tenon_events.down.sql", "apply the migration"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	// Again: a requirement already there is not reported.
	if out, err := runAdd(t, "", "--yes", "--dir", dir, "sse-relay"); err != nil || !strings.Contains(out, "sse-relay is already installed") ||
		strings.Contains(out, "sse is already installed") {
		t.Errorf("second add: %v\n%s", err, out)
	}
	for _, args := range [][]string{{"build", "./..."}, {"vet", "./..."}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, b)
		}
	}
}

// Two entries with migrations in one call get two versions.
func TestAddTwoMigrations(t *testing.T) {
	if testing.Short() {
		t.Skip("builds an application")
	}
	repo, _ := filepath.Abs("../..")
	dir := filepath.Join(t.TempDir(), "shop")
	if _, errOut, err := runCLI(t, "new", "app", dir, "--tenon", repo, "--module", "example.com/shop", "--db", "sqlite", "--no-deps"); err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	out, err := runAdd(t, "", "--yes", "--dir", dir, "jobs", "sse-relay")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"+++ migrations/0001_tenon_jobs.sqlite.up.sql", "+++ migrations/0002_tenon_events.sqlite.up.sql"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
