package build

import (
	"context"
	"slices"
	"testing"

	"github.com/smxgit/tenon/internal/project"
)

func TestPackageOf(t *testing.T) {
	for sym, want := range map[string]string{
		"github.com/a/b.(*T).M":                      "github.com/a/b",
		"net/http.(*Server).Serve":                   "net/http",
		"main.main":                                  "main",
		"type:*net/http.Server":                      runtimeData,
		"go:itab.*os.File,io.Writer":                 runtimeData,
		"$f64.3eb0000000000000":                      runtimeData,
		"sync/atomic.(*Pointer[net/http.x]).Load":    "sync/atomic",
		"slices.Sort[go.shape.[]string,go.shape.st]": "slices",
		"example.com/m/v2/internal/x.init.func1":     "example.com/m/v2/internal/x",
	} {
		if got := packageOf(sym); got != want {
			t.Errorf("packageOf(%q) = %q, want %q", sym, got, want)
		}
	}
}

func TestSizeReport(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	p := app(t)
	rep, err := SizeReport(context.Background(), p, project.Target{OS: "linux", Arch: "amd64"})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for i, ps := range rep {
		names[ps.Package] = true
		if ps.Size <= 0 || i > 0 && rep[i-1].Size < ps.Size {
			t.Fatalf("not sorted or empty at %d: %+v", i, rep)
		}
	}
	if !names["runtime"] || !names["main"] {
		t.Errorf("packages: %v", slices.Sorted(func(yield func(string) bool) {
			for n := range names {
				if !yield(n) {
					return
				}
			}
		}))
	}
}
