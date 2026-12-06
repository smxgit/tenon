// Package watch reports file changes under a directory by polling.
//
// The standard library has no file notification API, so the watcher walks
// the tree at a fixed interval and compares modification times and sizes.
// Changes that arrive close together are grouped into one batch: once a
// change is seen, the batch is returned when a scan shortly after finds
// nothing new.
package watch

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Kind classifies a changed file by what it takes to apply the change.
type Kind int

// File kinds.
const (
	Static   Kind = iota // any other file: served as is
	Go                   // .go, go.mod, go.sum: rebuild
	Templ                // .templ: templ generate, then rebuild
	Template             // .html, .tmpl, .gohtml: rebuild (templates are embedded)
	CSS                  // .css: Tailwind if configured, then stylesheet reload
	Config               // application*.yaml/.json, .env*: restart
)

var kindNames = [...]string{"static", "go", "templ", "template", "css", "config"}

func (k Kind) String() string {
	if k >= 0 && int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "unknown"
}

// Op is what happened to a file.
type Op int

// File operations.
const (
	Created Op = iota + 1
	Modified
	Removed
)

func (o Op) String() string {
	switch o {
	case Created:
		return "created"
	case Modified:
		return "modified"
	case Removed:
		return "removed"
	}
	return "unknown"
}

// Change is one changed file. Path is relative to the watched root and uses
// forward slashes.
type Change struct {
	Path string
	Op   Op
	Kind Kind
}

// Options configures a Watcher.
type Options struct {
	// Root is the directory to watch.
	Root string
	// Interval between two scans. Default 100ms.
	Interval time.Duration
	// Quiet is how long a batch waits for more changes once one is seen:
	// the batch is returned after a scan Quiet later finds nothing new.
	// Default 30ms, enough for formatters and checkouts that write several
	// files at once.
	Quiet time.Duration
	// MaxDelay bounds how long a batch can grow while files keep changing.
	// Default 1s.
	MaxDelay time.Duration
	// Ignore, if set, skips extra paths. rel is slash-separated and relative
	// to Root; returning true for a directory skips its whole subtree.
	Ignore func(rel string, isDir bool) bool
}

// Watcher polls a directory tree.
type Watcher struct {
	opts Options
	snap map[string]stamp
}

type stamp struct {
	mod  time.Time
	size int64
}

// New takes the initial snapshot of opts.Root.
func New(opts Options) (*Watcher, error) {
	if opts.Interval <= 0 {
		opts.Interval = 100 * time.Millisecond
	}
	if opts.Quiet <= 0 {
		opts.Quiet = 30 * time.Millisecond
	}
	if opts.MaxDelay <= 0 {
		opts.MaxDelay = time.Second
	}
	info, err := os.Stat(opts.Root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("watch: " + opts.Root + " is not a directory")
	}
	w := &Watcher{opts: opts}
	if w.snap, err = w.scan(); err != nil {
		return nil, err
	}
	return w, nil
}

// Next blocks until files change and returns the batch, sorted by path.
// It returns ctx.Err() when ctx ends, and an error if the root disappears.
func (w *Watcher) Next(ctx context.Context) ([]Change, error) {
	pending := map[string]Op{}
	var first time.Time
	timer := time.NewTimer(w.opts.Interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
		}
		next, err := w.scan()
		if err != nil {
			return nil, err
		}
		found := diff(w.snap, next, pending)
		w.snap = next
		if found && first.IsZero() {
			first = time.Now()
		}
		if len(pending) > 0 && (!found || time.Since(first) >= w.opts.MaxDelay) {
			return batch(pending), nil
		}
		if !found && !first.IsZero() {
			// Changes cancelled out (created then removed): wait again.
			first = time.Time{}
		}
		if found {
			timer.Reset(w.opts.Quiet)
		} else {
			timer.Reset(w.opts.Interval)
		}
	}
}

// diff merges the differences between two snapshots into pending and
// reports whether there were any.
func diff(old, next map[string]stamp, pending map[string]Op) bool {
	found := false
	for p, s := range next {
		o, ok := old[p]
		switch {
		case !ok:
			merge(pending, p, Created)
			found = true
		case o != s:
			merge(pending, p, Modified)
			found = true
		}
	}
	for p := range old {
		if _, ok := next[p]; !ok {
			merge(pending, p, Removed)
			found = true
		}
	}
	return found
}

// merge folds op into the pending operation of p.
func merge(pending map[string]Op, p string, op Op) {
	prev, ok := pending[p]
	switch {
	case !ok:
		pending[p] = op
	case prev == Created && op == Removed:
		delete(pending, p)
	case prev == Created:
		// Created then modified is still created.
	case prev == Removed && op == Created:
		pending[p] = Modified
	default:
		pending[p] = op
	}
}

func batch(pending map[string]Op) []Change {
	out := make([]Change, 0, len(pending))
	for p, op := range pending {
		out = append(out, Change{Path: p, Op: op, Kind: Classify(p)})
	}
	slices.SortFunc(out, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	return out
}

// scan walks the tree and records every watched file.
func (w *Watcher) scan() (map[string]stamp, error) {
	snap := make(map[string]stamp, len(w.snap))
	root := w.opts.Root
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return err
			}
			// A file removed during the walk, or an unreadable directory.
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if p == root {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if skipDir(d.Name()) || (w.opts.Ignore != nil && w.opts.Ignore(rel, true)) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || skipFile(d.Name()) || (w.opts.Ignore != nil && w.opts.Ignore(rel, false)) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		snap[rel] = stamp{mod: info.ModTime(), size: info.Size()}
		return nil
	})
	return snap, err
}

// skipDir reports directories never watched: hidden ones (.git, .idea…),
// dependencies, and test fixtures.
func skipDir(name string) bool {
	return strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "testdata"
}

// skipFile reports editor temporaries, files generated by the dev loop
// itself, which would otherwise trigger a second build, and SQLite
// databases, which the application writes while it runs.
func skipFile(name string) bool {
	base := name
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		base = strings.TrimSuffix(base, suffix)
	}
	switch path.Ext(base) {
	case ".db", ".sqlite", ".sqlite3":
		return true
	}
	switch {
	case strings.HasPrefix(name, ".#"), strings.HasPrefix(name, "#") && strings.HasSuffix(name, "#"),
		strings.HasSuffix(name, "~"), strings.HasSuffix(name, ".swp"), strings.HasSuffix(name, ".swx"),
		strings.HasSuffix(name, ".tmp"), name == "4913", name == ".DS_Store":
		return true
	case strings.HasSuffix(name, "_templ.go"), strings.HasPrefix(name, "zz_tenon_gen"):
		return true
	}
	return false
}

// Classify returns the kind of a slash-separated path.
func Classify(rel string) Kind {
	name := path.Base(rel)
	switch {
	case name == "go.mod" || name == "go.sum" || name == "go.work":
		return Go
	case name == ".env" || strings.HasPrefix(name, ".env."):
		return Config
	case strings.HasPrefix(name, "application") && (strings.HasSuffix(name, ".yaml") || strings.HasSuffix(name, ".json")):
		return Config
	}
	switch path.Ext(name) {
	case ".go":
		return Go
	case ".templ":
		return Templ
	case ".html", ".tmpl", ".gohtml":
		return Template
	case ".css":
		return CSS
	}
	return Static
}
