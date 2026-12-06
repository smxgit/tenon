package devrun

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/devtest"
	"github.com/smxgit/tenon/internal/devui"
	"github.com/smxgit/tenon/internal/watch"
)

// fakeTests is a runner whose tests block until canceled, or until release
// lets them finish.
type fakeTests struct {
	mu      sync.Mutex
	changed [][]string // the changed files of each Affected call
	active  atomic.Int32
	maxSeen atomic.Int32
	started chan struct{}
	release chan struct{}
}

func newFakeRunner(t *testing.T) (*runner, *fakeTests) {
	t.Helper()
	f := &fakeTests{started: make(chan struct{}, 100), release: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	r := &runner{o: Options{Tests: true}, log: slog.New(slog.DiscardHandler), dir: t.TempDir(), work: t.TempDir(), ctx: ctx}
	r.o.Output = io.Discard
	r.ui = devui.New(devui.Options{Addr: "localhost:8080"})
	r.affected = func(_ context.Context, _ string, changed []string) ([]string, bool, error) {
		f.mu.Lock()
		f.changed = append(f.changed, slices.Clone(changed))
		f.mu.Unlock()
		return []string{"example.com/m/a"}, false, nil
	}
	r.runTests = func(ctx context.Context, o devtest.RunOptions) (devtest.Result, error) {
		n := f.active.Add(1)
		defer f.active.Add(-1)
		for {
			m := f.maxSeen.Load()
			if n <= m || f.maxSeen.CompareAndSwap(m, n) {
				break
			}
		}
		f.started <- struct{}{}
		select {
		case <-ctx.Done():
			return devtest.Result{Canceled: true}, nil
		case <-f.release:
			return devtest.Result{Packages: []devtest.Package{{Path: "example.com/m/a", Status: devtest.Pass, Passed: 1}}, Passed: 1}, nil
		}
	}
	t.Cleanup(func() {
		cancel()
		r.shutdownTests()
		if n := f.active.Load(); n != 0 {
			t.Errorf("%d test runs outlive tenon dev", n)
		}
	})
	return r, f
}

func (f *fakeTests) wait(t *testing.T) {
	t.Helper()
	select {
	case <-f.started:
	case <-time.After(5 * time.Second):
		t.Fatal("no run started")
	}
}

func goChange(p string) []watch.Change { return []watch.Change{{Path: p, Kind: watch.Go}} }

func testsPage(r *runner) string {
	req := httptest.NewRequest("GET", "http://localhost:8080/_tenon/tests", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	w := httptest.NewRecorder()
	r.ui.ServeHTTP(w, req)
	return w.Body.String()
}

// Run all and a batch at the same time never run two go test at once, and
// none outlives tenon dev.
func TestConcurrentTestStarts(t *testing.T) {
	r, f := newFakeRunner(t)
	for range 20 {
		var wg sync.WaitGroup
		for range 3 {
			wg.Go(r.runAll)
		}
		wg.Go(func() { r.testBatch(goChange("a/a.go")) })
		wg.Wait()
	}
	if m := f.maxSeen.Load(); m > 1 {
		t.Errorf("%d runs at once", m)
	}
}

// A batch that cancels a run does not lose the files of that run: the next
// run covers both.
func TestCanceledChangesCarryOver(t *testing.T) {
	r, f := newFakeRunner(t)
	r.testBatch(goChange("/p/a/a.go"))
	f.wait(t)
	r.queueTests(goChange("/p/b/b.go")) // the start of the next cycle
	r.cancelTests()
	r.testBatch(goChange("/p/b/b.go"))
	f.wait(t)
	f.mu.Lock()
	last := f.changed[len(f.changed)-1]
	f.mu.Unlock()
	if !slices.Contains(last, "/p/a/a.go") || !slices.Contains(last, "/p/b/b.go") {
		t.Errorf("second run covers %v", last)
	}
	close(f.release)
}

// A full run that is canceled stays due.
func TestCanceledFullRunStaysDue(t *testing.T) {
	r, f := newFakeRunner(t)
	r.testBatch(nil)
	f.wait(t)
	r.queueTests(goChange("/p/b/b.go"))
	r.cancelTests()
	r.testBatch(goChange("/p/b/b.go"))
	f.wait(t)
	f.mu.Lock()
	n := len(f.changed)
	f.mu.Unlock()
	if n != 0 {
		t.Errorf("the run after a canceled full run used Affected: %d calls", n)
	}
	close(f.release)
}

// A build that fails after canceling the tests does not leave them
// "running".
func TestFailedBuildEndsRunning(t *testing.T) {
	r, f := newFakeRunner(t)
	r.testBatch(goChange("/p/a/a.go"))
	f.wait(t)
	if !strings.Contains(testsPage(r), "running") {
		t.Fatal("not running")
	}
	r.queueTests(goChange("/p/a/a.go"))
	r.cancelTests()
	r.settleTests() // the build failed
	if strings.Contains(testsPage(r), "running") {
		t.Error("still running after a failed build")
	}
}
