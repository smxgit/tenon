package ci

import (
	"encoding/xml"
	"slices"
	"strings"
	"testing"
)

const events = `{"Action":"start","Package":"example.com/m/a"}
{"Action":"run","Package":"example.com/m/a","Test":"TestOK"}
{"Action":"output","Package":"example.com/m/a","Test":"TestOK","Output":"=== RUN   TestOK\n"}
{"Action":"pass","Package":"example.com/m/a","Test":"TestOK","Elapsed":0.01}
{"Action":"run","Package":"example.com/m/a","Test":"TestBad"}
{"Action":"run","Package":"example.com/m/a","Test":"TestBad/sub"}
{"Action":"output","Package":"example.com/m/a","Test":"TestBad/sub","Output":"    a_test.go:9: got 1 <want> 2\n"}
{"Action":"fail","Package":"example.com/m/a","Test":"TestBad/sub","Elapsed":0}
{"Action":"fail","Package":"example.com/m/a","Test":"TestBad","Elapsed":0.02}
{"Action":"run","Package":"example.com/m/a","Test":"TestSkip"}
{"Action":"skip","Package":"example.com/m/a","Test":"TestSkip","Elapsed":0}
{"Action":"fail","Package":"example.com/m/a","Elapsed":0.5}
{"Action":"pass","Package":"example.com/m/b","Elapsed":0.1}
{"ImportPath":"example.com/m/c","Action":"build-output","Output":"c.go:3:1: syntax error\n"}
{"ImportPath":"example.com/m/c","Action":"build-fail"}
{"Action":"start","Package":"example.com/m/c"}
{"Action":"output","Package":"example.com/m/c","Output":"FAIL\texample.com/m/c [build failed]\n"}
{"Action":"fail","Package":"example.com/m/c","Elapsed":0}
`

type junit struct {
	Tests    int `xml:"tests,attr"`
	Failures int `xml:"failures,attr"`
	Suites   []struct {
		Name     string `xml:"name,attr"`
		Tests    int    `xml:"tests,attr"`
		Failures int    `xml:"failures,attr"`
		Skipped  int    `xml:"skipped,attr"`
		Cases    []struct {
			Name    string `xml:"name,attr"`
			Class   string `xml:"classname,attr"`
			Failure *struct {
				Text string `xml:",chardata"`
			} `xml:"failure"`
			Skipped *struct{} `xml:"skipped"`
		} `xml:"testcase"`
	} `xml:"testsuite"`
}

func TestJUnit(t *testing.T) {
	var out strings.Builder
	failed, err := JUnit(strings.NewReader(events), &out)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(failed, []string{"example.com/m/a", "example.com/m/c"}) {
		t.Errorf("failed %q", failed)
	}
	var j junit
	if err := xml.Unmarshal([]byte(out.String()), &j); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if len(j.Suites) != 3 || j.Suites[0].Name != "example.com/m/a" || j.Suites[0].Tests != 4 || j.Suites[0].Failures != 2 || j.Suites[0].Skipped != 1 {
		t.Fatalf("suites %+v", j.Suites)
	}
	sub := j.Suites[0].Cases[2]
	if sub.Name != "TestBad/sub" || sub.Failure == nil || !strings.Contains(sub.Failure.Text, "got 1 <want> 2") {
		t.Errorf("subtest %+v", sub)
	}
	if c := j.Suites[2].Cases; len(c) != 1 || c[0].Failure == nil || !strings.Contains(c[0].Failure.Text, "syntax error") {
		t.Errorf("build failure %+v", c)
	}
	if j.Tests != 5 || j.Failures != 3 {
		t.Errorf("totals %d %d", j.Tests, j.Failures)
	}
}

func FuzzJUnit(f *testing.F) {
	f.Add(events)
	f.Add("{\"Action\":\"fail\"}\nnot json\n")
	f.Fuzz(func(t *testing.T, in string) {
		JUnit(strings.NewReader(in), &strings.Builder{})
	})
}

const profile = `mode: atomic
example.com/m/a/a.go:3.10,5.2 2 1
example.com/m/a/a.go:5.2,7.3 1 0
example.com/m/a/a.go:9.1,9.20 1 0
example.com/m/b.go:1.1,2.2 1 4
example.com/m/a/a.go:9.1,9.20 1 3
`

func TestCobertura(t *testing.T) {
	var out strings.Builder
	if err := Cobertura(strings.NewReader(profile), "example.com/m", "/src/m", &out); err != nil {
		t.Fatal(err)
	}
	var c struct {
		LineRate string   `xml:"line-rate,attr"`
		Valid    int      `xml:"lines-valid,attr"`
		Covered  int      `xml:"lines-covered,attr"`
		Sources  []string `xml:"sources>source"`
		Packages []struct {
			Name    string `xml:"name,attr"`
			Classes []struct {
				Filename string `xml:"filename,attr"`
				Lines    []struct {
					Number int `xml:"number,attr"`
					Hits   int `xml:"hits,attr"`
				} `xml:"lines>line"`
			} `xml:"classes>class"`
		} `xml:"packages>package"`
	}
	if err := xml.Unmarshal([]byte(out.String()), &c); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	// a.go: lines 3,4,5 (5 shared: max 1), 6,7 at 0, 9 at 3 → 6 lines, 4 covered; b.go: 2 lines covered.
	if c.Valid != 8 || c.Covered != 6 || c.LineRate != "0.75" || c.Sources[0] != "/src/m" {
		t.Errorf("totals: valid %d covered %d rate %s sources %q", c.Valid, c.Covered, c.LineRate, c.Sources)
	}
	if len(c.Packages) != 2 || c.Packages[0].Name != "example.com/m" || c.Packages[1].Classes[0].Filename != "a/a.go" {
		t.Errorf("packages %+v", c.Packages)
	}
	if Cobertura(strings.NewReader("mode: set\nbad line\n"), "m", ".", &strings.Builder{}) == nil {
		t.Error("a malformed profile is accepted")
	}
}

func FuzzCobertura(f *testing.F) {
	f.Add(profile)
	f.Add("mode: set\nx.go:1.1,0.0 1 1\n")
	f.Fuzz(func(t *testing.T, in string) {
		Cobertura(strings.NewReader(in), "example.com/m", ".", &strings.Builder{})
	})
}
