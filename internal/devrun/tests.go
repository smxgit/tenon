package devrun

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/smxgit/tenon/internal/devtest"
	"github.com/smxgit/tenon/internal/devui"
	"github.com/smxgit/tenon/internal/watch"
)

// Tests that are due wait in a queue until a run of them finishes: a run
// that a new batch cancels, or that a failed build stops, leaves its files
// queued for the next one, so no change goes untested.
//
// startMu orders the starts and stops of runs: at most one go test runs at
// a time, and none outlives tenon dev. testMu guards the fields below.

// queueTests adds a batch to the tests that are due: every package for the
// first build (nil), none for a batch without Go or templ files.
func (r *runner) queueTests(batch []watch.Change) {
	if !r.o.Tests {
		return
	}
	r.testMu.Lock()
	defer r.testMu.Unlock()
	if batch == nil {
		r.dueAll = true
		return
	}
	for _, c := range batch {
		if c.Kind == watch.Go || c.Kind == watch.Templ {
			if r.dueFiles == nil {
				r.dueFiles = map[string]bool{}
			}
			r.dueFiles[c.Path] = true
		}
	}
}

// testBatch queues a batch that went live and starts the tests that are due.
func (r *runner) testBatch(batch []watch.Change) {
	if batch != nil && !hasKind(batch, watch.Go, watch.Templ) {
		return
	}
	r.queueTests(batch)
	r.startTests()
}

// runAll starts a run of every package, from the Dev UI's Run all.
func (r *runner) runAll() {
	r.queueTests(nil)
	r.startTests()
}

// cancelTests stops the running tests, if any, without waiting.
func (r *runner) cancelTests() {
	r.testMu.Lock()
	defer r.testMu.Unlock()
	if r.testCancel != nil {
		r.testCancel()
	}
}

// stopTests stops the running tests and waits for them to end; the caller
// holds startMu.
func (r *runner) stopTests() {
	r.testMu.Lock()
	cancel, done := r.testCancel, r.testDone
	r.testCancel, r.testDone = nil, nil
	r.testMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// settleTests stops the running tests after a failed build and shows the
// last result: what was due stays queued for the next build that goes live.
func (r *runner) settleTests() {
	if !r.o.Tests {
		return
	}
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.stopTests()
	r.ui.SetTests(r.idle())
}

// shutdownTests stops the tests for good, before cleanup removes the work
// directory.
func (r *runner) shutdownTests() {
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.testsClosed = true
	r.stopTests()
}

// idle is the state of tests when none runs.
func (r *runner) idle() devui.TestState {
	r.testMu.Lock()
	defer r.testMu.Unlock()
	return devui.TestState{Last: r.lastTests, At: r.lastAt, Coverage: &r.coverage}
}

// startTests replaces the running tests with a run of those that are due.
func (r *runner) startTests() {
	if !r.o.Tests {
		return
	}
	r.startMu.Lock()
	defer r.startMu.Unlock()
	r.stopTests()
	if r.testsClosed {
		return
	}
	r.testMu.Lock()
	full, files := r.dueAll, slices.Sorted(maps.Keys(r.dueFiles))
	if !full && len(files) == 0 {
		r.testMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	r.testCancel, r.testDone = cancel, done
	r.testMu.Unlock()
	state := r.idle()
	state.Running = true
	r.ui.SetTests(state)
	go func() {
		defer close(done)
		defer cancel()
		r.run(ctx, full, files)
	}()
}

// run runs the tests of a queue snapshot; a run that ends unqueues it.
func (r *runner) run(ctx context.Context, full bool, files []string) {
	var pkgs []string
	if !full {
		var all bool
		var err error
		pkgs, all, err = r.affected(ctx, r.dir, files)
		switch {
		case ctx.Err() != nil:
			return // the next run, or settleTests, sets the state
		case err != nil:
			r.log.Error("tenon dev: tests: " + err.Error())
			r.ui.SetTests(r.idle())
			return
		case all:
			full = true
		case len(pkgs) == 0:
			r.unqueue(full, files)
			r.ui.SetTests(r.idle())
			return
		}
	}
	if full {
		pkgs = nil
	}
	res, err := r.runTests(ctx, devtest.RunOptions{
		Dir: r.dir, Pkgs: pkgs, Race: r.o.TestRace,
		Env:     devtest.TestEnv(os.Environ()),
		Profile: filepath.Join(r.work, "cover.out"),
	})
	if ctx.Err() != nil || res.Canceled {
		return
	}
	if err != nil {
		r.log.Error("tenon dev: tests: " + err.Error())
		r.ui.SetTests(r.idle())
		return
	}
	r.coverage.Merge(res.Packages, res.Profile)
	r.unqueue(full, files)
	now := time.Now()
	r.testMu.Lock()
	r.lastTests, r.lastAt = &res, now
	r.testMu.Unlock()
	r.report(res)
	r.ui.SetTests(devui.TestState{Last: &res, Full: full, At: now, Coverage: &r.coverage})
}

// unqueue removes what a run covered; what was queued since stays.
func (r *runner) unqueue(full bool, files []string) {
	r.testMu.Lock()
	defer r.testMu.Unlock()
	if full {
		r.dueAll = false
	}
	for _, f := range files {
		delete(r.dueFiles, f)
	}
}

// report writes one line per run, then the output of each failure.
func (r *runner) report(res devtest.Result) {
	attrs := []any{"took", res.Took.Round(100 * time.Millisecond)}
	if cov, tot := r.coverage.Total(); tot > 0 {
		attrs = append(attrs, "coverage", fmt.Sprintf("%.1f%%", 100*float64(cov)/float64(tot)))
	}
	if res.Failed+res.BuildErrors > 0 {
		r.log.Error("tenon dev: tests: "+res.Summary(), attrs...)
	} else {
		r.log.Info("tenon dev: tests: "+res.Summary(), attrs...)
	}
	for _, p := range res.Packages {
		for _, f := range p.Failures {
			name := p.Path
			if f.Test != "" {
				name += " " + f.Test
			}
			fmt.Fprintf(r.o.Output, "--- %s\n%s", name, f.Output)
		}
	}
}
