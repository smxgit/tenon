package sbom

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Provenance identifiers.
const (
	StatementType  = "https://in-toto.io/Statement/v1"
	PredicateType  = "https://slsa.dev/provenance/v1"
	BuildType      = "https://github.com/smxgit/tenon/release/v1"
	builderPrefix  = "https://github.com/smxgit/tenon/"
	ProvenanceType = "application/vnd.in-toto+json"
)

// pseudo matches a Go pseudo-version: the go command's version of an
// untagged commit, ending in -<yyyymmddhhmmss>-<12 hex>.
var pseudo = regexp.MustCompile(`[-.]\d{14}-[0-9a-f]{12}(\+.*)?$`)

// Build says how a release was made.
type Build struct {
	// Tag is the released version, a tag unless it is a pseudo-version;
	// Commit its commit, Repository the repository's URL (https://...).
	Tag, Commit, Repository string
	// ConfigSHA256 is the hex digest of tenon.yaml.
	ConfigSHA256 string
	// Platform and RunURL come from the CI environment: Platform is ""
	// outside CI.
	Platform, RunURL string
	// GoVersion is the toolchain's (go1.27.4), TenonVersion Tenon's.
	GoVersion, TenonVersion string
}

// values is a JSON object of strings: digests, parameters, metadata.
type values map[string]string

type subject struct {
	Name   string `json:"name"`
	Digest values `json:"digest"`
}

type resource struct {
	URI    string `json:"uri"`
	Digest values `json:"digest"`
}

type provStatement struct {
	Type          string    `json:"_type"`
	Subject       []subject `json:"subject"`
	PredicateType string    `json:"predicateType"`
	Predicate     struct {
		BuildDefinition struct {
			BuildType          string `json:"buildType"`
			ExternalParameters struct {
				Version string `json:"version"`
				Tag     string `json:"tag,omitempty"`
				Config  struct {
					Path   string `json:"path"`
					Digest values `json:"digest"`
				} `json:"config"`
			} `json:"externalParameters"`
			InternalParameters   values     `json:"internalParameters"`
			ResolvedDependencies []resource `json:"resolvedDependencies,omitempty"`
		} `json:"buildDefinition"`
		RunDetails struct {
			Builder struct {
				ID string `json:"id"`
			} `json:"builder"`
			Metadata values `json:"metadata,omitempty"`
		} `json:"runDetails"`
	} `json:"predicate"`
}

// Provenance writes an in-toto statement with a SLSA provenance v1
// predicate: its subjects are the files, by base name and SHA-256,
// sorted by name.
func Provenance(w io.Writer, files []string, b Build) error {
	var st provStatement
	st.Type, st.PredicateType = StatementType, PredicateType
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		st.Subject = append(st.Subject, subject{filepath.Base(f), values{"sha256": hex.EncodeToString(sum[:])}})
	}
	slices.SortFunc(st.Subject, func(a, b subject) int { return strings.Compare(a.Name, b.Name) })
	bd := &st.Predicate.BuildDefinition
	bd.BuildType = BuildType
	bd.ExternalParameters.Version = b.Tag
	tag := b.Tag
	if pseudo.MatchString(tag) {
		tag = "" // an untagged commit: no tag ref exists
	}
	bd.ExternalParameters.Tag = tag
	bd.ExternalParameters.Config.Path = "tenon.yaml"
	bd.ExternalParameters.Config.Digest = values{"sha256": b.ConfigSHA256}
	bd.InternalParameters = values{"go": b.GoVersion, "tenon": b.TenonVersion}
	if b.Repository != "" {
		uri := "git+" + b.Repository
		if tag != "" {
			uri += "@refs/tags/" + tag
		}
		bd.ResolvedDependencies = []resource{{uri, values{"gitCommit": b.Commit}}}
	}
	rd := &st.Predicate.RunDetails
	rd.Builder.ID = builderPrefix + "local"
	if b.Platform != "" {
		rd.Builder.ID = builderPrefix + "ci/" + b.Platform
	}
	if b.RunURL != "" {
		rd.Metadata = values{"invocationId": b.RunURL}
	}
	return json.MarshalWrite(w, st, jsontext.WithIndent("  "), json.Deterministic(true))
}
