package sbom

import (
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"strings"
	"time"
	"uuid"
)

// CycloneDX media type, as OCI referrers and registries name it.
const CycloneDXType = "application/vnd.cyclonedx+json"

type cdxHash struct {
	Alg     string `json:"alg"`
	Content string `json:"content"`
}

type cdxLicenseID struct {
	ID string `json:"id"`
}

type cdxLicense struct {
	License    *cdxLicenseID `json:"license,omitzero"`
	Expression string        `json:"expression,omitempty"`
}

type cdxProperty struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type cdxComponent struct {
	Type       string        `json:"type"`
	BOMRef     string        `json:"bom-ref"`
	Name       string        `json:"name"`
	Version    string        `json:"version,omitempty"`
	PURL       string        `json:"purl"`
	Hashes     []cdxHash     `json:"hashes,omitempty"`
	Licenses   []cdxLicense  `json:"licenses,omitempty"`
	Properties []cdxProperty `json:"properties,omitempty"`
}

type cdxTool struct {
	Type    string `json:"type"`
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

type cdxDependency struct {
	Ref       string   `json:"ref"`
	DependsOn []string `json:"dependsOn"`
}

type cdxBOM struct {
	BOMFormat    string `json:"bomFormat"`
	SpecVersion  string `json:"specVersion"`
	SerialNumber string `json:"serialNumber"`
	Version      int    `json:"version"`
	Metadata     struct {
		Timestamp string `json:"timestamp"`
		Tools     struct {
			Components []cdxTool `json:"components"`
		} `json:"tools"`
		Component cdxComponent `json:"component"`
	} `json:"metadata"`
	Components   []cdxComponent  `json:"components"`
	Dependencies []cdxDependency `json:"dependencies"`
}

// CycloneDX writes d as a CycloneDX 1.6 JSON document. The same document
// always gives the same bytes: the serial number derives from the
// binary's digest.
func CycloneDX(w io.Writer, d *Document) error {
	bom := cdxBOM{BOMFormat: "CycloneDX", SpecVersion: "1.6", SerialNumber: "urn:uuid:" + serial(d.Main.SHA256), Version: 1}
	bom.Metadata.Timestamp = d.Created.UTC().Format(time.RFC3339)
	bom.Metadata.Tools.Components = []cdxTool{{Type: "application", Name: "tenon", Version: d.Tool}}
	main := cdxOf(d.Main, "application")
	main.Properties = append(main.Properties, cdxProperty{"tenon:target", d.Target.String()})
	if d.Archive != "" {
		main.Properties = append(main.Properties, cdxProperty{"tenon:archive", d.Archive})
	}
	for _, s := range d.Settings {
		main.Properties = append(main.Properties, cdxProperty{"go:build:" + s[0], s[1]})
	}
	bom.Metadata.Component = main
	dep := cdxDependency{Ref: main.BOMRef, DependsOn: []string{}}
	seen := map[string]bool{}
	for _, c := range append([]Component{d.Go}, d.Deps...) {
		// bom-refs are unique: a module replaced by one also in the build
		// list is the same component.
		if seen[c.PURL] {
			continue
		}
		seen[c.PURL] = true
		typ := "library"
		if c.Kind == "go" {
			typ = "platform"
		}
		cc := cdxOf(c, typ)
		bom.Components = append(bom.Components, cc)
		dep.DependsOn = append(dep.DependsOn, cc.BOMRef)
	}
	bom.Dependencies = []cdxDependency{dep}
	return json.MarshalWrite(w, bom, jsontext.WithIndent("  "))
}

func cdxOf(c Component, typ string) cdxComponent {
	out := cdxComponent{Type: typ, BOMRef: c.PURL, Name: c.Name, Version: c.Version, PURL: c.PURL}
	if c.SHA256 != "" {
		out.Hashes = []cdxHash{{"SHA-256", c.SHA256}}
	}
	switch len(c.Licenses) {
	case 0:
	case 1:
		if strings.Contains(c.Licenses[0], " ") { // an expression, from assets.lock
			out.Licenses = []cdxLicense{{Expression: c.Licenses[0]}}
		} else {
			out.Licenses = []cdxLicense{{License: &cdxLicenseID{c.Licenses[0]}}}
		}
	default:
		out.Licenses = []cdxLicense{{Expression: strings.Join(c.Licenses, " OR ")}}
	}
	if c.H1 != "" {
		out.Properties = append(out.Properties, cdxProperty{"go:h1", c.H1})
	}
	if c.Kind == "asset" {
		out.Properties = append(out.Properties, cdxProperty{"tenon:kind", "asset"})
	}
	return out
}

// serial is a UUID version 8 made of the first 16 bytes of a hex SHA-256:
// the same binary gives the same serial number.
func serial(sha string) string {
	var u uuid.UUID
	b, _ := hex.DecodeString(sha)
	copy(u[:], b)
	u[6] = u[6]&0x0f | 0x80
	u[8] = u[8]&0x3f | 0x80
	return u.String()
}
