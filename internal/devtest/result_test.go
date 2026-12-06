package devtest

import (
	"strings"
	"testing"
)

func parse(t *testing.T, stream string) Result {
	t.Helper()
	r, err := Parse(strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const passStream = `{"Action":"start","Package":"example.com/shop"}
{"Action":"run","Package":"example.com/shop","Test":"TestA"}
{"Action":"output","Package":"example.com/shop","Test":"TestA","Output":"=== RUN   TestA\n"}
{"Action":"pass","Package":"example.com/shop","Test":"TestA","Elapsed":0.01}
{"Action":"run","Package":"example.com/shop","Test":"TestB"}
{"Action":"pass","Package":"example.com/shop","Test":"TestB","Elapsed":0.01}
{"Action":"output","Package":"example.com/shop","Output":"ok  \texample.com/shop\t0.2s\tcoverage: 82.3% of statements\n"}
{"Action":"pass","Package":"example.com/shop","Elapsed":0.2}
`

func TestParsePass(t *testing.T) {
	r := parse(t, passStream)
	if len(r.Packages) != 1 || r.Packages[0].Status != Pass || r.Packages[0].Passed != 2 || r.Passed != 2 || r.Failed != 0 {
		t.Fatalf("%+v", r)
	}
	if s := r.Summary(); s != "2 passed" {
		t.Errorf("Summary = %q", s)
	}
}

func TestParseCoverage(t *testing.T) {
	if c := parse(t, passStream).Packages[0].Coverage; c != 82.3 {
		t.Errorf("coverage = %v", c)
	}
	none := `{"Action":"output","Package":"p","Output":"ok  \tp\t0.1s\tcoverage: [no statements]\n"}
{"Action":"pass","Package":"p","Elapsed":0.1}
`
	if c := parse(t, none).Packages[0].Coverage; c != -1 {
		t.Errorf("no statements coverage = %v", c)
	}
}

func TestParseFail(t *testing.T) {
	r := parse(t, `{"Action":"run","Package":"example.com/shop","Test":"TestPrice"}
{"Action":"output","Package":"example.com/shop","Test":"TestPrice","Output":"=== RUN   TestPrice\n"}
{"Action":"output","Package":"example.com/shop","Test":"TestPrice","Output":"    shop_test.go:12: got 1, want 2\n"}
{"Action":"output","Package":"example.com/shop","Test":"TestPrice","Output":"--- FAIL: TestPrice (0.00s)\n"}
{"Action":"fail","Package":"example.com/shop","Test":"TestPrice","Elapsed":0}
{"Action":"output","Package":"example.com/shop","Output":"FAIL\n"}
{"Action":"fail","Package":"example.com/shop","Elapsed":0.1}
`)
	p := r.Packages[0]
	if p.Status != Fail || r.Failed != 1 || len(p.Failures) != 1 {
		t.Fatalf("%+v", r)
	}
	f := p.Failures[0]
	if f.Test != "TestPrice" || f.File != "shop_test.go" || f.Line != 12 || !strings.Contains(f.Output, "got 1, want 2") {
		t.Errorf("failure %+v", f)
	}
	if s := r.Summary(); s != "0 passed, 1 failed (example.com/shop)" {
		t.Errorf("Summary = %q", s)
	}
}

func TestParseBuildError(t *testing.T) {
	r := parse(t, `{"ImportPath":"example.com/shop [example.com/shop.test]","Action":"build-output","Output":"# example.com/shop [example.com/shop.test]\n"}
{"ImportPath":"example.com/shop [example.com/shop.test]","Action":"build-output","Output":"./x_test.go:5:2: undefined: y\n"}
{"ImportPath":"example.com/shop [example.com/shop.test]","Action":"build-fail"}
{"Action":"start","Package":"example.com/shop"}
{"Action":"output","Package":"example.com/shop","Output":"FAIL\texample.com/shop [build failed]\n"}
{"Action":"fail","Package":"example.com/shop","Elapsed":0,"FailedBuild":"example.com/shop [example.com/shop.test]"}
`)
	p := r.Packages[0]
	if p.Status != BuildError || r.BuildErrors != 1 || len(p.Failures) != 1 {
		t.Fatalf("%+v", r)
	}
	if f := p.Failures[0]; f.File != "./x_test.go" || f.Line != 5 || !strings.Contains(f.Output, "undefined: y") {
		t.Errorf("failure %+v", f)
	}
	if s := r.Summary(); s != "1 build error (example.com/shop)" {
		t.Errorf("Summary = %q", s)
	}
}

func TestParseNoTests(t *testing.T) {
	r := parse(t, `{"Action":"start","Package":"example.com/m/c"}
{"Action":"output","Package":"example.com/m/c","Output":"?   \texample.com/m/c\t[no test files]\n"}
{"Action":"skip","Package":"example.com/m/c","Elapsed":0}
`)
	if r.Packages[0].Status != NoTests || r.Summary() != "no tests" {
		t.Errorf("%+v %q", r, r.Summary())
	}
}

func TestParseSubtests(t *testing.T) {
	r := parse(t, `{"Action":"run","Package":"p","Test":"TestT"}
{"Action":"run","Package":"p","Test":"TestT/a"}
{"Action":"run","Package":"p","Test":"TestT/b"}
{"Action":"output","Package":"p","Test":"TestT/b","Output":"    t_test.go:9: bad\n"}
{"Action":"pass","Package":"p","Test":"TestT/a"}
{"Action":"fail","Package":"p","Test":"TestT/b"}
{"Action":"fail","Package":"p","Test":"TestT"}
{"Action":"fail","Package":"p"}
`)
	p := r.Packages[0]
	if r.Failed != 1 || r.Passed != 1 || len(p.Failures) != 1 || p.Failures[0].Test != "TestT/b" {
		t.Errorf("%+v", r)
	}
}

func TestOutputCapped(t *testing.T) {
	var b strings.Builder
	b.WriteString(`{"Action":"run","Package":"p","Test":"TestBig"}` + "\n")
	line := strings.Repeat("x", 1000)
	for range 1100 {
		b.WriteString(`{"Action":"output","Package":"p","Test":"TestBig","Output":"` + line + `\n"}` + "\n")
	}
	b.WriteString(`{"Action":"fail","Package":"p","Test":"TestBig"}` + "\n" + `{"Action":"fail","Package":"p"}` + "\n")
	f := parse(t, b.String()).Packages[0].Failures[0]
	if len(f.Output) > maxOutput+len(truncated) || !strings.HasSuffix(f.Output, truncated) {
		t.Errorf("output %d bytes", len(f.Output))
	}
}

func TestParseIgnoresNonJSON(t *testing.T) {
	r := parse(t, "go: downloading x\n"+passStream)
	if r.Passed != 2 {
		t.Errorf("%+v", r)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(passStream)
	f.Add(`{"Action":"fail","Package":"p","FailedBuild":"p"}`)
	f.Add(`{"Action":"output","Package":"p","Test":"T","Output":"    a.go:1: x\n"}`)
	f.Fuzz(func(t *testing.T, s string) {
		r, err := Parse(strings.NewReader(s))
		if err == nil && (r.Passed < 0 || r.Failed < 0) {
			t.Fatal("negative counts")
		}
		_ = r.Summary()
	})
}

// A parent that fails on its own, after subtests that pass, keeps its
// message and its file:line.
func TestParseParentFailure(t *testing.T) {
	r := parse(t, `{"Action":"run","Package":"p","Test":"TestX"}
{"Action":"run","Package":"p","Test":"TestX/a"}
{"Action":"pass","Package":"p","Test":"TestX/a"}
{"Action":"output","Package":"p","Test":"TestX","Output":"    p_test.go:3: boom in parent\n"}
{"Action":"fail","Package":"p","Test":"TestX"}
{"Action":"fail","Package":"p"}
`)
	p := r.Packages[0]
	if r.Failed != 1 || r.Passed != 1 || len(p.Failures) != 1 {
		t.Fatalf("%+v", r)
	}
	f := p.Failures[0]
	if f.Test != "TestX" || !strings.Contains(f.Output, "boom in parent") || f.File != "p_test.go" || f.Line != 3 {
		t.Errorf("%+v", f)
	}
}
