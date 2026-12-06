package sbom

import (
	"bytes"
	"encoding/json/v2"
	"testing"
)

func TestNamespace(t *testing.T) {
	d := sample()
	if got := Namespace("https://github.com/acme/shop", d); got != "https://github.com/acme/shop/sbom/shop-1.0.0-linux-arm64-0123456789abcdef" {
		t.Errorf("namespace %s", got)
	}
	if got := Namespace("", d); got != "https://spdx.org/spdxdocs/tenon/shop-1.0.0-linux-arm64-0123456789abcdef" {
		t.Errorf("namespace without source %s", got)
	}
}

func TestSPDX(t *testing.T) {
	var a, b bytes.Buffer
	if err := SPDX(&a, sample(), "https://example.com/ns"); err != nil {
		t.Fatal(err)
	}
	if err := SPDX(&b, sample(), "https://example.com/ns"); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Error("two writes differ")
	}
	type pkg struct {
		SPDXID           string `json:"SPDXID"`
		Name             string `json:"name"`
		VersionInfo      string `json:"versionInfo"`
		DownloadLocation string `json:"downloadLocation"`
		LicenseConcluded string `json:"licenseConcluded"`
		LicenseDeclared  string `json:"licenseDeclared"`
		CopyrightText    string `json:"copyrightText"`
		Comment          string `json:"comment"`
		Checksums        []struct {
			Algorithm     string `json:"algorithm"`
			ChecksumValue string `json:"checksumValue"`
		} `json:"checksums"`
		ExternalRefs []struct {
			ReferenceCategory string `json:"referenceCategory"`
			ReferenceType     string `json:"referenceType"`
			ReferenceLocator  string `json:"referenceLocator"`
		} `json:"externalRefs"`
	}
	var doc struct {
		SPDXVersion       string `json:"spdxVersion"`
		DataLicense       string `json:"dataLicense"`
		SPDXID            string `json:"SPDXID"`
		Name              string `json:"name"`
		DocumentNamespace string `json:"documentNamespace"`
		CreationInfo      struct {
			Created  string   `json:"created"`
			Creators []string `json:"creators"`
		} `json:"creationInfo"`
		Packages      []pkg `json:"packages"`
		Relationships []struct {
			SPDXElementID      string `json:"spdxElementId"`
			RelationshipType   string `json:"relationshipType"`
			RelatedSPDXElement string `json:"relatedSpdxElement"`
		} `json:"relationships"`
	}
	if err := json.Unmarshal(a.Bytes(), &doc); err != nil {
		t.Fatalf("%v\n%s", err, a.Bytes())
	}
	if doc.SPDXVersion != "SPDX-2.3" || doc.DataLicense != "CC0-1.0" || doc.SPDXID != "SPDXRef-DOCUMENT" || doc.Name != "shop-1.0.0-linux-arm64" || doc.DocumentNamespace != "https://example.com/ns" {
		t.Errorf("header %+v", doc)
	}
	if doc.CreationInfo.Created != "2026-12-06T10:00:00Z" || len(doc.CreationInfo.Creators) != 1 || doc.CreationInfo.Creators[0] != "Tool: tenon-v0.7.0" {
		t.Errorf("creation %+v", doc.CreationInfo)
	}
	if len(doc.Packages) != 5 {
		t.Fatalf("packages %+v", doc.Packages)
	}
	main := doc.Packages[0]
	if main.SPDXID != "SPDXRef-Package-0" || main.Name != "example.com/shop" || main.VersionInfo != "v1.0.0" || main.DownloadLocation != "NOASSERTION" ||
		main.LicenseConcluded != "NOASSERTION" || main.LicenseDeclared != "MIT" || main.CopyrightText != "NOASSERTION" ||
		len(main.Checksums) != 1 || main.Checksums[0].Algorithm != "SHA256" || main.Checksums[0].ChecksumValue != binSum ||
		len(main.ExternalRefs) != 1 || main.ExternalRefs[0].ReferenceCategory != "PACKAGE-MANAGER" || main.ExternalRefs[0].ReferenceType != "purl" || main.ExternalRefs[0].ReferenceLocator != "pkg:golang/example.com/shop@v1.0.0" {
		t.Errorf("main %+v", main)
	}
	byName := map[string]pkg{}
	for _, p := range doc.Packages {
		byName[p.Name] = p
	}
	if dual := byName["example.com/dual"]; dual.LicenseDeclared != "Apache-2.0 OR MIT" || dual.Comment != "go.sum h1:abc=" || dual.Checksums != nil {
		t.Errorf("dual %+v", dual)
	}
	if none := byName["example.com/none"]; none.LicenseDeclared != "NOASSERTION" {
		t.Errorf("none %+v", none)
	}
	if htmx := byName["htmx.org"]; len(htmx.Checksums) != 1 || htmx.Checksums[0].ChecksumValue != "fd25" || htmx.ExternalRefs[0].ReferenceLocator != "pkg:npm/htmx.org@4.0.2" {
		t.Errorf("htmx %+v", htmx)
	}
	r := doc.Relationships
	if len(r) != 5 || r[0].SPDXElementID != "SPDXRef-DOCUMENT" || r[0].RelationshipType != "DESCRIBES" || r[0].RelatedSPDXElement != "SPDXRef-Package-0" {
		t.Fatalf("relationships %+v", r)
	}
	for i, rel := range r[1:] {
		if rel.SPDXElementID != "SPDXRef-Package-0" || rel.RelationshipType != "DEPENDS_ON" || rel.RelatedSPDXElement != doc.Packages[i+1].SPDXID {
			t.Errorf("relationship %d %+v", i+1, rel)
		}
	}
}
