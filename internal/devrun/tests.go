package devrun

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/smxgit/tenon/internal/devtest"
	"github.com/smxgit/tenon/internal/devui"
	"github.com/smxgit/tenon/internal/watch"
)

// testBatch starts the tests a batch can affect, after it went live: every
// package for the first build, none for a batch without Go or templ files.
func (r *runner) testBatch(batch []watch.Change) {
	if !r.o.Tests {
		return
	}
	if batch == nil {
		r.startTests(nil, true)
		return
	}
	if !hasKind(batch, watch.Go, watch.Templ) {
		return
	}
	var changed []string
	for _, c := range batch {
		changed = append(changed, c.Path)
	}
	r.startTests(changed, false)
}

// runAll starts a run of every package, from the Dev UI's Run all.
func (r *runner) runAll() {
	if r.o.Tests {
		r.startTests(nil, true)
	}
}

// cancelTests stops the running tests, if any, without waiting.
func (r *runner) cancelTests() {
	r.testMu.Lock()
	defer r.testMu.Unlock()
	if r.testCancel != nil {
		r.testCancel()
	}
}

// stopTests stops the running tests and waits for them to end.
func (r *runner) stopTests() {
	r.testMu.Lock()
	cancel, done := r.testCancel, r.testDone
	r.testMu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// startTests cancels the running tests and starts a run: of every package
// when full, else of those changed can affect.
func (r *runner) startTests(changed []string, full bool) {
	r.stopTests()
	ctx, cancel := context.WithCancel(r.ctx)
	done := make(chan struct{})
	r.testMu.Lock()
	r.testCancel, r.testDone = cancel, done
	last, at := r.lastTests, r.lastAt
	r.testMu.Unlock()
	r.ui.SetTests(devui.TestState{Running: true, Last: last, At: at, Coverage: &r.coverage})
	go func() {
		defer close(done)
		defer cancel()
		var pkgs []string
		if !full {
			var all bool
			var err error
			pkgs, all, err = devtest.Affected(ctx, r.dir, changed)
			switch {
			case ctx.Err() != nil:
				return
			case err != nil:
				r.log.Error("tenon dev: tests: " + err.Error())
				r.ui.SetTests(devui.TestState{Last: last, At: at, Coverage: &r.coverage})
				return
			case all:
				full = true
			case len(pkgs) == 0:
				r.ui.SetTests(devui.TestState{Last: last, At: at, Coverage: &r.coverage})
				return
			}
		}
		if full {
			pkgs = nil
		}
		res, err := devtest.Run(ctx, devtest.RunOptions{
			Dir: r.dir, Pkgs: pkgs, Race: r.o.TestRace,
			Env:     devtest.TestEnv(os.Environ()),
			Profile: filepath.Join(r.work, "cover.out"),
		})
		if ctx.Err() != nil || res.Canceled {
			return // the next run, or the end of tenon dev, sets the state
		}
		if err != nil {
			r.log.Error("tenon dev: tests: " + err.Error())
			r.ui.SetTests(devui.TestState{Last: last, At: at, Coverage: &r.coverage})
			return
		}
		r.coverage.Merge(res.Packages, res.Profile)
		now := time.Now()
		r.testMu.Lock()
		r.lastTests, r.lastAt = &res, now
		r.testMu.Unlock()
		r.report(res)
		r.ui.SetTests(devui.TestState{Last: &res, Full: full, At: now, Coverage: &r.coverage})
	}()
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
