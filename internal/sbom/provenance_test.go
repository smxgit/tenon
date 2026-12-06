package sbom

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type statement struct {
	Type    string `json:"_type"`
	Subject []struct {
		Name   string            `json:"name"`
		Digest map[string]string `json:"digest"`
	} `json:"subject"`
	PredicateType string `json:"predicateType"`
	Predicate     struct {
		BuildDefinition struct {
			BuildType          string `json:"buildType"`
			ExternalParameters struct {
				Tag    string `json:"tag"`
				Config struct {
					Path   string            `json:"path"`
					Digest map[string]string `json:"digest"`
				} `json:"config"`
			} `json:"externalParameters"`
			InternalParameters   map[string]string `json:"internalParameters"`
			ResolvedDependencies []struct {
				URI    string            `json:"uri"`
				Digest map[string]string `json:"digest"`
			} `json:"resolvedDependencies"`
		} `json:"buildDefinition"`
		RunDetails struct {
			Builder struct {
				ID string `json:"id"`
			} `json:"builder"`
			Metadata map[string]string `json:"metadata"`
		} `json:"runDetails"`
	} `json:"predicate"`
}

func provenance(t *testing.T, subjects []string, b Build) statement {
	t.Helper()
	var buf bytes.Buffer
	if err := Provenance(&buf, subjects, b); err != nil {
		t.Fatal(err)
	}
	var s statement
	if err := json.Unmarshal(buf.Bytes(), &s); err != nil {
		t.Fatalf("%v\n%s", err, buf.Bytes())
	}
	return s
}

func TestProvenance(t *testing.T) {
	dir := t.TempDir()
	var files []string
	sums := map[string]string{}
	for _, name := range []string{"shop_1.0.0_linux_amd64.tar.gz", "shop_1.0.0_darwin_arm64.tar.gz"} {
		f := filepath.Join(dir, name)
		if err := os.WriteFile(f, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(name))
		sums[name] = hex.EncodeToString(sum[:])
		files = append(files, f)
	}
	b := Build{Tag: "v1.0.0", Commit: "c0ffee", Repository: "https://github.com/acme/shop", ConfigSHA256: "aa11",
		Platform: "github", RunURL: "https://github.com/acme/shop/actions/runs/1", GoVersion: "go1.27.4", TenonVersion: "v0.7.0"}
	s := provenance(t, files, b)
	if s.Type != "https://in-toto.io/Statement/v1" || s.PredicateType != "https://slsa.dev/provenance/v1" {
		t.Errorf("types %s %s", s.Type, s.PredicateType)
	}
	if len(s.Subject) != 2 || s.Subject[0].Name != "shop_1.0.0_darwin_arm64.tar.gz" || s.Subject[1].Name != "shop_1.0.0_linux_amd64.tar.gz" ||
		s.Subject[0].Digest["sha256"] != sums["shop_1.0.0_darwin_arm64.tar.gz"] || s.Subject[1].Digest["sha256"] != sums["shop_1.0.0_linux_amd64.tar.gz"] {
		t.Errorf("subjects %+v", s.Subject)
	}
	bd := s.Predicate.BuildDefinition
	if bd.BuildType != "https://github.com/smxgit/tenon/release/v1" || bd.ExternalParameters.Tag != "v1.0.0" ||
		bd.ExternalParameters.Config.Path != "tenon.yaml" || bd.ExternalParameters.Config.Digest["sha256"] != "aa11" {
		t.Errorf("build definition %+v", bd)
	}
	if bd.InternalParameters["go"] != "go1.27.4" || bd.InternalParameters["tenon"] != "v0.7.0" {
		t.Errorf("internal %+v", bd.InternalParameters)
	}
	if len(bd.ResolvedDependencies) != 1 || bd.ResolvedDependencies[0].URI != "git+https://github.com/acme/shop@refs/tags/v1.0.0" || bd.ResolvedDependencies[0].Digest["gitCommit"] != "c0ffee" {
		t.Errorf("dependencies %+v", bd.ResolvedDependencies)
	}
	rd := s.Predicate.RunDetails
	if rd.Builder.ID != "https://github.com/smxgit/tenon/ci/github" || rd.Metadata["invocationId"] != "https://github.com/acme/shop/actions/runs/1" {
		t.Errorf("run %+v", rd)
	}
	var again bytes.Buffer
	var first bytes.Buffer
	Provenance(&first, files, b)
	Provenance(&again, []string{files[1], files[0]}, b)
	if !bytes.Equal(first.Bytes(), again.Bytes()) {
		t.Error("subject order changes the bytes")
	}
}

// TestProvenanceLocal: outside CI the builder is local and there is no
// invocation id.
func TestProvenanceLocal(t *testing.T) {
	f := filepath.Join(t.TempDir(), "SHA256SUMS")
	os.WriteFile(f, []byte("x"), 0o644)
	s := provenance(t, []string{f}, Build{Tag: "v1.0.0", Commit: "c", Repository: "https://example.com/shop"})
	if s.Predicate.RunDetails.Builder.ID != "https://github.com/smxgit/tenon/local" {
		t.Errorf("builder %s", s.Predicate.RunDetails.Builder.ID)
	}
	if _, ok := s.Predicate.RunDetails.Metadata["invocationId"]; ok {
		t.Errorf("metadata %+v", s.Predicate.RunDetails.Metadata)
	}
}

func TestProvenanceMissingFile(t *testing.T) {
	if err := Provenance(&bytes.Buffer{}, []string{filepath.Join(t.TempDir(), "nope")}, Build{}); err == nil {
		t.Error("no error for a missing subject")
	}
}

// TestProvenancePseudoVersion: an untagged release names no tag ref.
func TestProvenancePseudoVersion(t *testing.T) {
	f := filepath.Join(t.TempDir(), "a")
	os.WriteFile(f, []byte("x"), 0o644)
	for _, v := range []string{"v0.0.0-20261206101500-abcdef123456", "v1.2.4-0.20261206101500-abcdef123456", "v1.3.0-rc.1.0.20261206101500-abcdef123456"} {
		var buf bytes.Buffer
		if err := Provenance(&buf, []string{f}, Build{Tag: v, Commit: "c", Repository: "https://example.com/shop"}); err != nil {
			t.Fatal(err)
		}
		s := buf.String()
		if strings.Contains(s, "refs/tags") || strings.Contains(s, `"tag"`) || !strings.Contains(s, `"git+https://example.com/shop"`) || !strings.Contains(s, `"version": "`+v+`"`) {
			t.Errorf("%s:\n%s", v, s)
		}
	}
}
