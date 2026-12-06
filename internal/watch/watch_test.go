package watch

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"
	"time"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// next runs w.Next in the bubble while act changes files, and returns the batch.
func next(t *testing.T, w *Watcher, act func()) []Change {
	t.Helper()
	type result struct {
		c   []Change
		err error
	}
	ch := make(chan result, 1)
	go func() {
		c, err := w.Next(context.Background())
		ch <- result{c, err}
	}()
	synctest.Wait()
	act()
	r := <-ch
	if r.err != nil {
		t.Fatal(r.err)
	}
	return r.c
}

func TestBatches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		write(t, root, "main.go", "package main")
		write(t, root, "views/old.html", "old")
		w, err := New(Options{Root: root})
		if err != nil {
			t.Fatal(err)
		}

		got := next(t, w, func() {
			write(t, root, "main.go", "package main // changed")
			write(t, root, "views/new.html", "new")
			if err := os.Remove(filepath.Join(root, "views/old.html")); err != nil {
				t.Fatal(err)
			}
			write(t, root, "static/app.css", "body{}")
		})
		want := []Change{
			{"main.go", Modified, Go},
			{"static/app.css", Created, CSS},
			{"views/new.html", Created, Template},
			{"views/old.html", Removed, Template},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("batch = %v\nwant    %v", got, want)
		}

		// The snapshot moved on: the next batch only has the new change.
		got = next(t, w, func() { write(t, root, "application.yaml", "a: 1") })
		if want := []Change{{"application.yaml", Created, Config}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("second batch = %v", got)
		}
	})
}

func TestGroupsCloseChanges(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		w, err := New(Options{Root: root, Interval: 100 * time.Millisecond, Quiet: 100 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		got := next(t, w, func() {
			// A save spread over three scans, like a formatter rewriting files.
			go func() {
				for i, name := range []string{"a.go", "b.go", "c.go"} {
					write(t, root, name, "package x")
					if i < 2 {
						time.Sleep(60 * time.Millisecond)
					}
				}
			}()
		})
		if len(got) != 3 {
			t.Fatalf("batch = %v, want the three files together", got)
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Fatalf("batch took %v", d)
		}
	})
}

func TestMaxDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		w, err := New(Options{Root: root, Interval: 100 * time.Millisecond, MaxDelay: 300 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		defer func() { cancel(); <-done }()
		go func() {
			defer close(done)
			// A file that never stops changing.
			for i := 0; ctx.Err() == nil; i++ {
				write(t, root, "log.txt", string(make([]byte, i)))
				time.Sleep(50 * time.Millisecond)
			}
		}()
		start := time.Now()
		got, err := w.Next(ctx)
		if err != nil || len(got) != 1 {
			t.Fatalf("Next = %v, %v", got, err)
		}
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Fatalf("batch held for %v despite MaxDelay", d)
		}
	})
}

func TestCreatedThenRemovedIsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		w, err := New(Options{Root: root})
		if err != nil {
			t.Fatal(err)
		}
		got := next(t, w, func() {
			go func() {
				write(t, root, "tmp.go", "x")
				// Seen by the scan at 100ms, gone by the quiet scan at 130ms.
				time.Sleep(115 * time.Millisecond)
				os.Remove(filepath.Join(root, "tmp.go"))
				time.Sleep(time.Second)
				write(t, root, "real.go", "x")
			}()
		})
		if want := []Change{{"real.go", Created, Go}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("batch = %v", got)
		}
	})
}

func TestIgnored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		w, err := New(Options{Root: root, Ignore: func(rel string, isDir bool) bool {
			return isDir && rel == "dist"
		}})
		if err != nil {
			t.Fatal(err)
		}
		got := next(t, w, func() {
			for _, rel := range []string{
				".git/index", "node_modules/x/index.js", "vendor/m/m.go", "testdata/f.txt",
				"dist/app.js", "views/home_templ.go", "zz_tenon_gen.go",
				"main.go~", ".#main.go", "#main.go#", ".main.go.swp", "4913", ".DS_Store",
			} {
				write(t, root, rel, "x")
			}
			write(t, root, "main.go", "package main")
		})
		if want := []Change{{"main.go", Created, Go}}; !reflect.DeepEqual(got, want) {
			t.Fatalf("batch = %v", got)
		}
	})
}

func TestContextAndRootErrors(t *testing.T) {
	if _, err := New(Options{Root: filepath.Join(t.TempDir(), "missing")}); err == nil {
		t.Fatal("New on a missing root: no error")
	}
	f := filepath.Join(t.TempDir(), "file")
	write(t, filepath.Dir(f), "file", "x")
	if _, err := New(Options{Root: f}); err == nil {
		t.Fatal("New on a file: no error")
	}

	synctest.Test(t, func(t *testing.T) {
		root := t.TempDir()
		w, err := New(Options{Root: root})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if _, err := w.Next(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Next = %v, want deadline", err)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Next(context.Background()); err == nil {
			t.Fatal("Next after the root was removed: no error")
		}
	})
}

func TestClassify(t *testing.T) {
	tests := map[string]Kind{
		"main.go": Go, "go.mod": Go, "go.sum": Go, "pkg/x_test.go": Go,
		"views/home.templ":    Templ,
		"templates/list.html": Template, "a.tmpl": Template, "b.gohtml": Template,
		"static/app.css":   CSS,
		"application.yaml": Config, "config/application-dev.json": Config, ".env": Config, ".env.dev": Config,
		"static/logo.svg": Static, "README.md": Static, "deploy/kubernetes.yaml": Static,
	}
	for p, want := range tests {
		if got := Classify(p); got != want {
			t.Errorf("Classify(%q) = %v, want %v", p, got, want)
		}
	}
}

func BenchmarkScan(b *testing.B) {
	root := b.TempDir()
	for i := range 2000 {
		dir := filepath.Join(root, "pkg", string(rune('a'+i%26)))
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, "f"+string(rune('a'+i/26%26))+string(rune('a'+i%7))+".go"), []byte("x"), 0o644)
	}
	w, err := New(Options{Root: root})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(len(w.snap)), "files")
	for b.Loop() {
		if _, err := w.scan(); err != nil {
			b.Fatal(err)
		}
	}
}

// Files the application writes while it runs, such as a SQLite database
// in the project directory, must not restart it.
func TestSkipsRuntimeFiles(t *testing.T) {
	for _, name := range []string{"notes.db", "notes.db-wal", "notes.db-shm", "notes.db-journal", "app.sqlite", "app.sqlite3", "app.sqlite3-wal"} {
		if !skipFile(name) {
			t.Errorf("%s is watched", name)
		}
	}
	for _, name := range []string{"main.go", "schema.sql", "db.go", "dbconfig.yaml"} {
		if skipFile(name) {
			t.Errorf("%s is skipped", name)
		}
	}
}
