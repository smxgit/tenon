package sbom

import (
	"bytes"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/project"
)

const binSum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// sample is a document as Read writes it.
func sample() *Document {
	return &Document{
		Name: "shop", Version: "1.0.0", Target: project.Target{OS: "linux", Arch: "arm64"}, Archive: "shop_1.0.0_linux_arm64.tar.gz",
		Tool:    "v0.7.0",
		Created: epoch,
		Main:    Component{Kind: "application", Name: "example.com/shop", Version: "v1.0.0", PURL: "pkg:golang/example.com/shop@v1.0.0", SHA256: binSum, Licenses: []string{"MIT"}},
		Go:      Component{Kind: "go", Name: "stdlib", Version: "1.27.4", PURL: "pkg:golang/stdlib@1.27.4"},
		Deps: []Component{
			{Kind: "library", Name: "example.com/dual", Version: "v2.0.0", PURL: "pkg:golang/example.com/dual@v2.0.0", H1: "h1:abc=", Licenses: []string{"Apache-2.0", "MIT"}},
			{Kind: "library", Name: "example.com/none", Version: "v0.1.0", PURL: "pkg:golang/example.com/none@v0.1.0", H1: "h1:def="},
			{Kind: "asset", Name: "htmx.org", Version: "4.0.2", PURL: "pkg:npm/htmx.org@4.0.2", SHA256: "fd25", Licenses: []string{"0BSD"}},
		},
		Settings: [][2]string{{"GOOS", "linux"}, {"GOARCH", "arm64"}, {"vcs.revision", "abc"}},
	}
}

type cdxGot struct {
	Type    string `json:"type"`
	BOMRef  string `json:"bom-ref"`
	Name    string `json:"name"`
	Version string `json:"version"`
	PURL    string `json:"purl"`
	Hashes  []struct {
		Alg     string `json:"alg"`
		Content string `json:"content"`
	} `json:"hashes"`
	Licenses []struct {
		License *struct {
			ID string `json:"id"`
		} `json:"license"`
		Expression string `json:"expression"`
	} `json:"licenses"`
	Properties []struct {
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"properties"`
}

func (c cdxGot) prop(name string) string {
	for _, p := range c.Properties {
		if p.Name == name {
			return p.Value
		}
	}
	return ""
}

func TestCycloneDX(t *testing.T) {
	var a, b bytes.Buffer
	if err := CycloneDX(&a, sample()); err != nil {
		t.Fatal(err)
	}
	if err := CycloneDX(&b, sample()); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("two writes differ")
	}
	var bom struct {
		BOMFormat    string `json:"bomFormat"`
		SpecVersion  string `json:"specVersion"`
		SerialNumber string `json:"serialNumber"`
		Version      int    `json:"version"`
		Metadata     struct {
			Timestamp string `json:"timestamp"`
			Tools     struct {
				Components []cdxGot `json:"components"`
			} `json:"tools"`
			Component cdxGot `json:"component"`
		} `json:"metadata"`
		Components   []cdxGot `json:"components"`
		Dependencies []struct {
			Ref       string   `json:"ref"`
			DependsOn []string `json:"dependsOn"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(a.Bytes(), &bom); err != nil {
		t.Fatalf("%v\n%s", err, a.Bytes())
	}
	if bom.BOMFormat != "CycloneDX" || bom.SpecVersion != "1.6" || bom.Version != 1 {
		t.Errorf("header %+v", bom)
	}
	if bom.SerialNumber != "urn:uuid:01234567-89ab-8def-8123-456789abcdef" {
		t.Errorf("serial %s", bom.SerialNumber)
	}
	m := bom.Metadata
	if m.Timestamp != "2026-12-06T10:00:00Z" || len(m.Tools.Components) != 1 || m.Tools.Components[0].Name != "tenon" || m.Tools.Components[0].Version != "v0.7.0" {
		t.Errorf("metadata %+v", m)
	}
	mc := m.Component
	if mc.Type != "application" || mc.BOMRef != "pkg:golang/example.com/shop@v1.0.0" || mc.Name != "example.com/shop" || mc.Version != "v1.0.0" ||
		len(mc.Hashes) != 1 || mc.Hashes[0].Alg != "SHA-256" || mc.Hashes[0].Content != binSum {
		t.Errorf("main %+v", mc)
	}
	if mc.prop("tenon:archive") != "shop_1.0.0_linux_arm64.tar.gz" || mc.prop("go:build:GOARCH") != "arm64" || mc.prop("tenon:target") != "linux/arm64" {
		t.Errorf("main properties %+v", mc.Properties)
	}
	if len(mc.Licenses) != 1 || mc.Licenses[0].License == nil || mc.Licenses[0].License.ID != "MIT" {
		t.Errorf("main licences %+v", mc.Licenses)
	}
	if len(bom.Components) != 4 {
		t.Fatalf("components %+v", bom.Components)
	}
	byRef := map[string]cdxGot{}
	for _, c := range bom.Components {
		byRef[c.BOMRef] = c
	}
	if c := byRef["pkg:golang/stdlib@1.27.4"]; c.Type != "platform" || c.Name != "stdlib" {
		t.Errorf("go %+v", c)
	}
	dual := byRef["pkg:golang/example.com/dual@v2.0.0"]
	if dual.Type != "library" || dual.prop("go:h1") != "h1:abc=" || len(dual.Licenses) != 1 || dual.Licenses[0].Expression != "Apache-2.0 OR MIT" || len(dual.Hashes) != 0 {
		t.Errorf("dual %+v", dual)
	}
	if !strings.Contains(a.String(), `"pkg:golang/example.com/none@v0.1.0"`) {
		t.Error("none missing")
	}
	if none := byRef["pkg:golang/example.com/none@v0.1.0"]; none.Licenses != nil {
		t.Errorf("none has licences %+v", none.Licenses)
	}
	htmx := byRef["pkg:npm/htmx.org@4.0.2"]
	if htmx.Type != "library" || len(htmx.Hashes) != 1 || htmx.Hashes[0].Content != "fd25" || htmx.prop("tenon:kind") != "asset" {
		t.Errorf("htmx %+v", htmx)
	}
	if len(bom.Dependencies) != 1 || bom.Dependencies[0].Ref != mc.BOMRef || len(bom.Dependencies[0].DependsOn) != 4 {
		t.Errorf("dependencies %+v", bom.Dependencies)
	}
}

// TestCycloneDXNoLicences: a component without licences has no licenses
// key, and a document without archive no tenon:archive.
func TestCycloneDXNoLicences(t *testing.T) {
	d := sample()
	d.Main.Licenses, d.Archive = nil, ""
	var b bytes.Buffer
	if err := CycloneDX(&b, d); err != nil {
		t.Fatal(err)
	}
	var bom struct {
		Metadata struct {
			Component map[string]any `json:"component"`
		} `json:"metadata"`
	}
	if err := json.Unmarshal(b.Bytes(), &bom); err != nil {
		t.Fatal(err)
	}
	if _, ok := bom.Metadata.Component["licenses"]; ok || strings.Contains(b.String(), "tenon:archive") {
		t.Errorf("%s", b.String())
	}
}

// TestCycloneDXUniqueRefs: two components with one PURL (a module
// replaced by another in the build list) give one component; an
// expression is written as one.
func TestCycloneDXUniqueRefs(t *testing.T) {
	d := sample()
	d.Deps = append(d.Deps, d.Deps[0])
	d.Deps[2].Licenses = []string{"MIT OR Apache-2.0"}
	var b bytes.Buffer
	if err := CycloneDX(&b, d); err != nil {
		t.Fatal(err)
	}
	var bom struct {
		Components   []cdxGot `json:"components"`
		Dependencies []struct {
			DependsOn []string `json:"dependsOn"`
		} `json:"dependencies"`
	}
	if err := json.Unmarshal(b.Bytes(), &bom); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range bom.Components {
		if seen[c.BOMRef] {
			t.Errorf("bom-ref %s twice", c.BOMRef)
		}
		seen[c.BOMRef] = true
		if c.Name == "htmx.org" && (len(c.Licenses) != 1 || c.Licenses[0].License != nil || c.Licenses[0].Expression != "MIT OR Apache-2.0") {
			t.Errorf("htmx licences %+v", c.Licenses)
		}
	}
	if len(bom.Components) != 4 || len(bom.Dependencies[0].DependsOn) != 4 {
		t.Errorf("%d components, %d dependencies", len(bom.Components), len(bom.Dependencies[0].DependsOn))
	}
}
