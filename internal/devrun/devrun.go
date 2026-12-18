// Package devrun is the dev mode loop: watch the project, build, start the
// new instance next to the old one, switch the proxy once it is ready, then
// stop the old one.
package devrun

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/smxgit/tenon/internal/devbuild"
	"github.com/smxgit/tenon/internal/devproxy"
	"github.com/smxgit/tenon/internal/devtest"
	"github.com/smxgit/tenon/internal/devui"
	"github.com/smxgit/tenon/internal/gen"
	"github.com/smxgit/tenon/internal/watch"
)

// Options configures Run.
type Options struct {
	// Dir is the project directory (the module root). Default ".".
	Dir string
	// Pkg is the main package, relative to Dir. Default ".".
	Pkg string
	// Addr is where the proxy listens. Default "localhost:8080".
	Addr string
	// Env is added to the application's environment. TENON_PROFILE
	// defaults to dev when neither Env nor the environment sets it.
	Env []string
	// Tailwind, if set, is the command that rebuilds the stylesheet.
	Tailwind []string
	// Output receives the application's stdout and stderr. Default os.Stderr.
	Output io.Writer
	// Log receives dev mode messages. Default: discarded.
	Log *slog.Logger
	// Interval between two scans of the project. Default 100ms.
	Interval time.Duration
	// ReadyTimeout bounds the wait for a new instance. Default 30s.
	ReadyTimeout time.Duration
	// OnListen, if set, is called with the proxy address once it listens.
	OnListen func(addr net.Addr)
	// OnSwitch, if set, is called after each change is live, with how long
	// it took from the end of the change batch.
	OnSwitch func(took time.Duration)
	// Audit, if set, runs the audit for the Dev UI's Audit page.
	Audit func(ctx context.Context) (string, error)
	// Tests runs the affected tests after each change that goes live.
	Tests bool
	// TestRace runs them with the race detector.
	TestRace bool
	// Editor is the URL template that opens a file in the editor, with
	// {file} and {line}, from TENON_EDITOR; "" means VS Code.
	Editor string
}

// Run serves the project until ctx ends.
func Run(ctx context.Context, o Options) error {
	r, err := newRunner(o)
	if err != nil {
		return err
	}
	defer r.cleanup()
	r.ctx = ctx
	defer r.shutdownTests() // before cleanup removes the coverage profile
	ln, err := net.Listen("tcp", r.o.Addr)
	if err != nil {
		return err
	}
	r.ui = devui.New(devui.Options{
		Name: r.appName(), Profile: r.profile(), Addr: ln.Addr().String(),
		Dir: r.dir, Pkg: r.o.Pkg, App: devui.SocketApp(r.mgmtSocket), Audit: r.o.Audit,
		Editor: r.o.Editor, Module: r.modulePath(), RunAll: r.runAll,
	})
	r.ui.SetTests(devui.TestState{Off: !r.o.Tests})
	stopDev, err := r.listenDev()
	if err != nil {
		return err
	}
	defer stopDev()
	r.proxy.SetUI(r.ui)
	srv := &http.Server{Handler: r.proxy, ReadHeaderTimeout: 10 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()
	r.log.Info("tenon dev: proxy listening", "addr", "http://"+ln.Addr().String())
	if r.o.OnListen != nil {
		r.o.OnListen(ln.Addr())
	}

	w, err := watch.New(watch.Options{Root: r.dir, Interval: r.o.Interval, Ignore: r.ignore})
	if err != nil {
		return err
	}
	r.cycle(ctx, nil)
	for {
		batch, err := w.Next(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		r.log.Info("tenon dev: changed", "files", describe(batch))
		r.cycle(ctx, batch)
	}
}

type runner struct {
	o     Options
	log   *slog.Logger
	dir   string
	work  string
	root  *os.Root
	proxy *devproxy.Proxy
	ui    *devui.UI // nil until Run listens
	// devSock is the socket dev builds send events to, "" before Run.
	devSock string
	ctx     context.Context

	// affected and runTests are devtest.Affected and devtest.Run; tests
	// replace them.
	affected func(ctx context.Context, dir string, changed []string) ([]string, bool, error)
	runTests func(ctx context.Context, o devtest.RunOptions) (devtest.Result, error)

	startMu     sync.Mutex
	testMu      sync.Mutex
	testsClosed bool
	dueAll      bool
	dueFiles    map[string]bool
	testCancel  context.CancelFunc
	testDone    chan struct{}
	lastTests   *devtest.Result
	lastAt      time.Time
	coverage    devtest.Coverage
	// generated is the slash path, relative to dir, of the Tailwind
	// output: the watcher skips it so that writing it does not start
	// another cycle.
	generated string

	n       int
	mu      sync.Mutex
	current *instance
}

func newRunner(o Options) (*runner, error) {
	if o.Dir == "" {
		o.Dir = "."
	}
	if o.Pkg == "" {
		o.Pkg = "."
	}
	if o.Addr == "" {
		o.Addr = "localhost:8080"
	}
	if o.Output == nil {
		o.Output = os.Stderr
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.ReadyTimeout <= 0 {
		o.ReadyTimeout = 30 * time.Second
	}
	dir, err := filepath.Abs(o.Dir)
	if err != nil {
		return nil, err
	}
	var generated string
	if len(o.Tailwind) > 0 {
		// Fail now rather than at the first build: a missing or
		// non-executable binary is a setup problem, not a code problem.
		if _, err := exec.LookPath(o.Tailwind[0]); err != nil {
			return nil, fmt.Errorf("tenon dev: Tailwind command: %w", err)
		}
		out := tailwindOutput(o.Tailwind)
		if out == "" {
			return nil, errors.New("tenon dev: the Tailwind command needs -o or --output, the stylesheet it writes")
		}
		if !filepath.IsAbs(out) {
			out = filepath.Join(dir, out)
		}
		rel, err := filepath.Rel(dir, out)
		if err == nil && !strings.HasPrefix(rel, "..") {
			generated = filepath.ToSlash(rel)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		return nil, fmt.Errorf("tenon dev: %s is not a module root (no go.mod)", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	// A short path: unix socket paths are limited to about 100 bytes.
	work, err := os.MkdirTemp("", "tenon-dev-")
	if err != nil {
		root.Close()
		return nil, err
	}
	return &runner{o: o, log: o.Log, dir: dir, work: work, root: root, proxy: devproxy.New(o.Log), generated: generated,
		affected: devtest.Affected, runTests: devtest.Run}, nil
}

func (r *runner) cleanup() {
	r.mu.Lock()
	cur := r.current
	r.current = nil
	r.mu.Unlock()
	if cur != nil {
		cur.stop()
	}
	r.root.Close()
	os.RemoveAll(r.work)
}

// cycle rebuilds and restarts for a batch of changes (nil: the first build).
func (r *runner) cycle(ctx context.Context, batch []watch.Change) {
	start := time.Now()
	if batch == nil || hasKind(batch, watch.Go, watch.Templ) {
		r.queueTests(batch)
		r.cancelTests() // the build needs the CPU; the next run replaces it
	}
	if err := r.build(ctx, batch); err != nil {
		if ctx.Err() != nil {
			return
		}
		r.fail(err)
		r.settleTests()
		return
	}
	next, err := r.start(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return
		}
		r.fail(err)
		r.settleTests()
		return
	}
	r.mu.Lock()
	prev := r.current
	r.current = next
	r.mu.Unlock()
	r.proxy.SetBackend(next.appSock)
	r.proxy.SetProblem(nil, nil)
	if batch != nil && onlyKind(batch, watch.CSS) {
		r.proxy.ReloadCSS()
	} else {
		r.proxy.Reload()
	}
	took := time.Since(start)
	r.setBuild(devui.BuildState{OK: true, Took: took, At: time.Now()})
	r.log.Info("tenon dev: live", "instance", next.n, "took", took.Round(time.Millisecond))
	if r.o.OnSwitch != nil {
		r.o.OnSwitch(took)
	}
	r.testBatch(batch)
	if prev != nil {
		go prev.stop()
	}
}

func (r *runner) fail(err error) {
	r.setBuild(devui.BuildState{Title: failTitle(err), At: time.Now()})
	if be, ok := errors.AsType[*devbuild.Error](err); ok {
		r.log.Error("tenon dev: "+be.Error(), "diagnostics", len(be.Diags))
		r.proxy.SetProblem(devproxy.FromBuildError(be), r.root)
		return
	}
	if se, ok := errors.AsType[*startError](err); ok {
		r.log.Error("tenon dev: " + se.msg)
		r.proxy.SetProblem(&devproxy.Problem{Title: "Application failed to start", Step: "start", Output: se.output}, nil)
		return
	}
	r.log.Error("tenon dev: " + err.Error())
	r.proxy.SetProblem(&devproxy.Problem{Title: "Dev mode error", Step: "tenon dev", Output: err.Error()}, nil)
}

// build runs the generators the batch needs, then go build.
func (r *runner) build(ctx context.Context, batch []watch.Change) error {
	first := batch == nil
	if first || hasKind(batch, watch.Templ) {
		if cmd := devbuild.TemplCommand(r.dir); cmd != nil && (!first || r.hasTempl()) {
			if err := devbuild.Run(ctx, r.dir, nil, "templ generate", devbuild.ParseGo, cmd...); err != nil {
				return err
			}
		}
	}
	if first || hasKind(batch, watch.Go, watch.Templ) {
		if err := generate(r.dir); err != nil {
			return err
		}
	}
	if len(r.o.Tailwind) > 0 && (first || hasKind(batch, watch.CSS, watch.Template, watch.Templ, watch.Go)) {
		if err := devbuild.Run(ctx, r.dir, nil, "tailwind", nil, r.o.Tailwind...); err != nil {
			return err
		}
	}
	r.n++
	bin := filepath.Join(r.work, "app-"+strconv.Itoa(r.n))
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	return devbuild.GoBuild(ctx, r.dir, r.o.Pkg, bin, nil, "tenondev")
}

// generate runs tenon generate on the module, as a build step.
func generate(dir string) error {
	if _, err := gen.Tree(dir); err != nil {
		out := err.Error()
		return &devbuild.Error{Step: "tenon generate", Output: out, Diags: devbuild.ParseGo(out, dir), Err: err}
	}
	return nil
}

func (r *runner) hasTempl() bool {
	found := false
	filepath.WalkDir(r.dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipAll
		}
		if d.IsDir() && p != r.dir && strings.HasPrefix(d.Name(), ".") {
			return filepath.SkipDir
		}
		if strings.HasSuffix(p, ".templ") {
			found = true
		}
		return nil
	})
	return found
}

// instance is one running build of the application.
type instance struct {
	n        int
	bin      string
	appSock  string
	mgmtSock string
	cmd      *exec.Cmd
	tail     *tailBuffer
	exited   chan struct{}
	waitErr  error
	stopping chan struct{}
}

type startError struct{ msg, output string }

func (e *startError) Error() string { return e.msg }

// start launches the last build on fresh sockets and waits for /readyz.
func (r *runner) start(ctx context.Context) (*instance, error) {
	n := r.n
	in := &instance{
		n:        n,
		bin:      filepath.Join(r.work, "app-"+strconv.Itoa(n)),
		appSock:  filepath.Join(r.work, "app-"+strconv.Itoa(n)+".sock"),
		mgmtSock: filepath.Join(r.work, "mgmt-"+strconv.Itoa(n)+".sock"),
		tail:     &tailBuffer{max: 32 << 10},
		exited:   make(chan struct{}),
		stopping: make(chan struct{}),
	}
	if runtime.GOOS == "windows" {
		in.bin += ".exe"
	}
	cmd := exec.Command(in.bin)
	cmd.Dir = r.dir
	cmd.Env = r.env(in)
	out := io.MultiWriter(r.o.Output, in.tail)
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	in.cmd = cmd
	go func() {
		in.waitErr = cmd.Wait()
		close(in.exited)
		os.Remove(in.bin)
		select {
		case <-in.stopping:
		default:
			r.exited(in)
		}
	}()

	if err := waitReady(ctx, in, r.o.ReadyTimeout); err != nil {
		in.stop()
		return nil, &startError{msg: "instance " + strconv.Itoa(n) + ": " + err.Error(), output: in.tail.String()}
	}
	return in, nil
}

// env builds the instance environment: the caller's, then Options.Env, then
// the dev mode addresses, which always win.
func (r *runner) env(in *instance) []string {
	// TENON_EDITOR is for tenon dev: the application refuses unknown
	// TENON_ variables.
	env := slices.DeleteFunc(append(os.Environ(), r.o.Env...), func(kv string) bool { return strings.HasPrefix(kv, "TENON_EDITOR=") })
	hasProfile := slices.ContainsFunc(env, func(kv string) bool { return strings.HasPrefix(kv, "TENON_PROFILE=") })
	if !hasProfile {
		env = append(env, "TENON_PROFILE=dev")
	}
	env = append(env,
		"TENON_SERVER_ADDR=unix:"+in.appSock,
		"TENON_MANAGEMENT_ADDR=unix:"+in.mgmtSock,
	)
	if r.devSock != "" {
		env = append(env, "TENON_DEV_SOCKET="+r.devSock)
	}
	return env
}

// exited reports an instance that stopped on its own.
func (r *runner) exited(in *instance) {
	r.mu.Lock()
	current := r.current == in
	r.mu.Unlock()
	if !current {
		return
	}
	msg := "application exited"
	if in.waitErr != nil {
		msg += ": " + in.waitErr.Error()
	}
	r.log.Error("tenon dev: " + msg)
	r.setBuild(devui.BuildState{Title: "Application exited", At: time.Now()})
	r.proxy.SetProblem(&devproxy.Problem{Title: "Application exited", Step: "run", Output: in.tail.String()}, nil)
}

// waitReady polls /readyz on the management socket.
func waitReady(ctx context.Context, in *instance, timeout time.Duration) error {
	client := &http.Client{
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", in.mgmtSock)
		}},
		Timeout: time.Second,
	}
	defer client.CloseIdleConnections()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if resp, err := client.Get("http://app/readyz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-in.exited:
			if in.waitErr != nil {
				return fmt.Errorf("exited before it was ready: %w", in.waitErr)
			}
			return errors.New("exited before it was ready")
		case <-deadline.C:
			return fmt.Errorf("not ready after %v", timeout)
		case <-tick.C:
		}
	}
}

// stop asks the instance to shut down, then kills it after 10 seconds.
func (in *instance) stop() {
	select {
	case <-in.stopping:
		<-in.exited
		return
	default:
		close(in.stopping)
	}
	if runtime.GOOS == "windows" {
		in.cmd.Process.Kill()
	} else {
		in.cmd.Process.Signal(os.Interrupt)
	}
	select {
	case <-in.exited:
	case <-time.After(10 * time.Second):
		in.cmd.Process.Kill()
		<-in.exited
	}
	os.Remove(in.appSock)
	os.Remove(in.mgmtSock)
}

func hasKind(batch []watch.Change, kinds ...watch.Kind) bool {
	return slices.ContainsFunc(batch, func(c watch.Change) bool { return slices.Contains(kinds, c.Kind) })
}

func onlyKind(batch []watch.Change, k watch.Kind) bool {
	return len(batch) > 0 && !slices.ContainsFunc(batch, func(c watch.Change) bool { return c.Kind != k })
}

func describe(batch []watch.Change) string {
	const max = 5
	names := make([]string, 0, max)
	for i, c := range batch {
		if i == max {
			names = append(names, "+"+strconv.Itoa(len(batch)-max)+" more")
			break
		}
		names = append(names, c.Path)
	}
	return strings.Join(names, ", ")
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}

// ignore skips files that the dev loop writes itself.
func (r *runner) ignore(rel string, isDir bool) bool {
	if isDir {
		// data/files holds the files module's zones (files.dir by
		// default): a write there is not a change to the code. data/
		// itself may be a Go package of the application.
		return rel == "data/files"
	}
	return rel == r.generated
}

// tailwindOutput returns the -o / --output argument of a Tailwind command.
func tailwindOutput(args []string) string {
	for i, a := range args {
		switch {
		case (a == "-o" || a == "--output") && i+1 < len(args):
			return args[i+1]
		case strings.HasPrefix(a, "--output="):
			return strings.TrimPrefix(a, "--output=")
		case strings.HasPrefix(a, "-o") && len(a) > 2 && !strings.HasPrefix(a, "--"):
			return a[2:]
		}
	}
	return ""
}

// failTitle is what the Dev UI's top bar says about err.
func failTitle(err error) string {
	if be, ok := errors.AsType[*devbuild.Error](err); ok {
		return "Build failed: " + be.Error()
	}
	if _, ok := errors.AsType[*startError](err); ok {
		return "Application failed to start"
	}
	return "Dev mode error: " + err.Error()
}

func (r *runner) setBuild(s devui.BuildState) {
	if r.ui != nil {
		r.ui.SetBuild(s)
	}
}

// mgmtSocket is the management socket of the current instance, "" when
// none runs.
func (r *runner) mgmtSocket() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current == nil {
		return ""
	}
	return r.current.mgmtSock
}

// appName is the last element of the module path.
func (r *runner) appName() string {
	if mod := r.modulePath(); mod != "" {
		return path.Base(mod)
	}
	return filepath.Base(r.dir)
}

// modulePath is the module path from go.mod, "" when unknown.
func (r *runner) modulePath() string {
	b, err := os.ReadFile(filepath.Join(r.dir, "go.mod"))
	if err == nil {
		for line := range strings.Lines(string(b)) {
			if mod, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
				return strings.Trim(strings.TrimSpace(mod), `"`)
			}
		}
	}
	return ""
}

// profile is TENON_PROFILE as the instances get it.
func (r *runner) profile() string {
	p := "dev"
	for _, kv := range append(os.Environ(), r.o.Env...) {
		if v, ok := strings.CutPrefix(kv, "TENON_PROFILE="); ok {
			p = v
		}
	}
	return p
}
