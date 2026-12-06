package devtest

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

const profile = `mode: set
example.com/m/a/a.go:3.18,3.32 1 1
example.com/m/a/a.go:5.18,5.32 1 0
example.com/m/b/b.go:5.20,5.44 2 1
`

func TestParseProfile(t *testing.T) {
	p, err := ParseProfile(strings.NewReader(profile))
	if err != nil {
		t.Fatal(err)
	}
	if p.Mode != "set" || len(p.Files) != 2 || len(p.Files["example.com/m/a/a.go"]) != 2 {
		t.Fatalf("%+v", p)
	}
	if b := p.Files["example.com/m/b/b.go"][0]; b != (Block{StartLine: 5, StartCol: 20, EndLine: 5, EndCol: 44, Stmts: 2, Count: 1}) {
		t.Errorf("block %+v", b)
	}
}

func TestParseProfileErrors(t *testing.T) {
	for _, src := range []string{
		"example.com/m/a/a.go:3.18,3.32 1 1\n",
		"mode: set\nexample.com/m/a/a.go:3.18 1 1\n",
		"mode: set\nexample.com/m/a/a.go:x.18,3.32 1 1\n",
	} {
		_, err := ParseProfile(strings.NewReader(src))
		if err == nil || !strings.Contains(err.Error(), "line ") {
			t.Errorf("%q: err = %v", src, err)
		}
	}
}

func FuzzParseProfile(f *testing.F) {
	f.Add(profile)
	f.Add("mode: count\na.go:1.1,2.2 3 4\n")
	f.Fuzz(func(t *testing.T, s string) {
		p, err := ParseProfile(strings.NewReader(s))
		if err == nil {
			var c Coverage
			c.Merge(nil, p)
			cov, tot := c.Total()
			if cov > tot || cov < 0 {
				t.Fatalf("covered %d of %d", cov, tot)
			}
		}
	})
}

func TestCoverageMerge(t *testing.T) {
	var c Coverage
	p1, _ := ParseProfile(strings.NewReader(profile))
	c.Merge([]Package{{Path: "example.com/m/a", Status: Pass}, {Path: "example.com/m/b", Status: Pass}}, p1)
	if cov, tot := c.Total(); cov != 3 || tot != 4 {
		t.Fatalf("total %d/%d", cov, tot)
	}
	p2, _ := ParseProfile(strings.NewReader("mode: set\nexample.com/m/a/a.go:3.18,3.32 1 1\nexample.com/m/a/a.go:5.18,5.32 1 1\n"))
	c.Merge([]Package{{Path: "example.com/m/a", Status: Pass}}, p2)
	if cov, tot := c.Total(); cov != 4 || tot != 4 {
		t.Errorf("after partial run %d/%d", cov, tot)
	}
	fs := c.Files("example.com/m/a")
	if len(fs) != 1 || fs[0] != (FileCover{Name: "example.com/m/a/a.go", Covered: 2, Total: 2}) {
		t.Errorf("files %+v", fs)
	}
	if bs := c.Blocks("example.com/m/b/b.go"); len(bs) != 1 {
		t.Errorf("b blocks %+v", bs)
	}
	// A package that failed to build keeps its last coverage.
	c.Merge([]Package{{Path: "example.com/m/b", Status: BuildError}}, &Profile{Mode: "set", Files: map[string][]Block{}})
	if bs := c.Blocks("example.com/m/b/b.go"); len(bs) != 1 {
		t.Error("build error dropped b's coverage")
	}
}

func TestRunProfile(t *testing.T) {
	dir := module(t, nil)
	r, err := Run(context.Background(), RunOptions{Dir: dir, Pkgs: []string{"example.com/m/a"}, Profile: filepath.Join(t.TempDir(), "c.out")})
	if err != nil {
		t.Fatal(err)
	}
	if r.Profile == nil || len(r.Profile.Files["example.com/m/a/a.go"]) != 2 || r.Packages[0].Coverage != 50 {
		t.Errorf("%+v %+v", r.Profile, r.Packages)
	}
}
