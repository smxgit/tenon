package sbom

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"strconv"
	"strings"
	"time"
)

type spdxChecksum struct {
	Algorithm     string `json:"algorithm"`
	ChecksumValue string `json:"checksumValue"`
}

type spdxRef struct {
	ReferenceCategory string `json:"referenceCategory"`
	ReferenceType     string `json:"referenceType"`
	ReferenceLocator  string `json:"referenceLocator"`
}

type spdxPackage struct {
	SPDXID           string         `json:"SPDXID"`
	Name             string         `json:"name"`
	VersionInfo      string         `json:"versionInfo,omitempty"`
	DownloadLocation string         `json:"downloadLocation"`
	FilesAnalyzed    bool           `json:"filesAnalyzed"`
	Checksums        []spdxChecksum `json:"checksums,omitempty"`
	LicenseConcluded string         `json:"licenseConcluded"`
	LicenseDeclared  string         `json:"licenseDeclared"`
	CopyrightText    string         `json:"copyrightText"`
	Comment          string         `json:"comment,omitempty"`
	ExternalRefs     []spdxRef      `json:"externalRefs"`
	PrimaryPurpose   string         `json:"primaryPackagePurpose,omitempty"`
}

type spdxRelationship struct {
	SPDXElementID      string `json:"spdxElementId"`
	RelationshipType   string `json:"relationshipType"`
	RelatedSPDXElement string `json:"relatedSpdxElement"`
}

type spdxDocument struct {
	SPDXVersion       string `json:"spdxVersion"`
	DataLicense       string `json:"dataLicense"`
	SPDXID            string `json:"SPDXID"`
	Name              string `json:"name"`
	DocumentNamespace string `json:"documentNamespace"`
	CreationInfo      struct {
		Created  string   `json:"created"`
		Creators []string `json:"creators"`
	} `json:"creationInfo"`
	Packages      []spdxPackage      `json:"packages"`
	Relationships []spdxRelationship `json:"relationships"`
}

// docName is <name>-<version>-<os>-<arch>[-<variant>].
func docName(d *Document) string {
	parts := []string{d.Name}
	if d.Version != "" {
		parts = append(parts, d.Version)
	}
	return strings.Join(append(parts, strings.Split(d.Target.String(), "/")...), "-")
}

// Namespace is the SPDX document namespace of d under the project's
// source URL (release.SourceOf), or under spdx.org's when it has none.
// The binary's digest makes it unique per build.
func Namespace(source string, d *Document) string {
	base := strings.TrimSuffix(source, "/") + "/sbom"
	if source == "" {
		base = "https://spdx.org/spdxdocs/tenon"
	}
	return base + "/" + docName(d) + "-" + d.Main.SHA256[:min(16, len(d.Main.SHA256))]
}

// SPDX writes d as an SPDX 2.3 JSON document.
func SPDX(w io.Writer, d *Document, namespace string) error {
	doc := spdxDocument{SPDXVersion: "SPDX-2.3", DataLicense: "CC0-1.0", SPDXID: "SPDXRef-DOCUMENT", Name: docName(d), DocumentNamespace: namespace}
	doc.CreationInfo.Created = d.Created.UTC().Format(time.RFC3339)
	doc.CreationInfo.Creators = []string{"Tool: tenon-" + cmp.Or(d.Tool, "unknown")}
	for i, c := range append([]Component{d.Main, d.Go}, d.Deps...) {
		p := spdxPackage{
			SPDXID: "SPDXRef-Package-" + strconv.Itoa(i), Name: c.Name, VersionInfo: c.Version,
			DownloadLocation: "NOASSERTION", LicenseConcluded: "NOASSERTION", LicenseDeclared: "NOASSERTION", CopyrightText: "NOASSERTION",
			ExternalRefs: []spdxRef{{"PACKAGE-MANAGER", "purl", c.PURL}},
		}
		if len(c.Licenses) > 0 {
			p.LicenseDeclared = strings.Join(c.Licenses, " OR ")
		}
		if c.SHA256 != "" {
			p.Checksums = []spdxChecksum{{"SHA256", c.SHA256}}
		}
		if c.H1 != "" {
			p.Comment = "go.sum " + c.H1
		}
		switch c.Kind {
		case "application":
			p.PrimaryPurpose = "APPLICATION"
		case "go", "library", "asset":
			p.PrimaryPurpose = "LIBRARY"
		}
		doc.Packages = append(doc.Packages, p)
		rel := spdxRelationship{"SPDXRef-Package-0", "DEPENDS_ON", p.SPDXID}
		if i == 0 {
			rel = spdxRelationship{"SPDXRef-DOCUMENT", "DESCRIBES", p.SPDXID}
		}
		doc.Relationships = append(doc.Relationships, rel)
	}
	return json.MarshalWrite(w, doc, jsontext.WithIndent("  "))
}
