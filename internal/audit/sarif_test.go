package audit

import (
	"bytes"
	"encoding/json/v2"
	"strings"
	"testing"
)

func TestSARIF(t *testing.T) {
	fs := []Finding{
		{Check: "rules", Rule: "tls-insecure", File: "main.go", Line: 12, Message: "m1", Blocking: true},
		{Check: "rules", Rule: "weak-rand", File: "a.go", Line: 3, Message: "m2", Blocking: true, Allowed: "fixture"},
		{Check: "vulns", Rule: "GO-2026-0002", Message: "m3"},
	}
	var b bytes.Buffer
	if err := SARIF(&b, []string{"rules", "vulns", "secrets"}, fs, "v0.7.0"); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Version string `json:"version"`
		Runs    []struct {
			Tool struct {
				Driver struct {
					Name    string `json:"name"`
					Version string `json:"version"`
					Rules   []struct {
						ID string `json:"id"`
					} `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			AutomationDetails struct {
				ID string `json:"id"`
			} `json:"automationDetails"`
			Results []struct {
				RuleID    string `json:"ruleId"`
				Level     string `json:"level"`
				Locations []struct {
					PhysicalLocation struct {
						ArtifactLocation struct {
							URI string `json:"uri"`
						} `json:"artifactLocation"`
						Region struct {
							StartLine int `json:"startLine"`
						} `json:"region"`
					} `json:"physicalLocation"`
				} `json:"locations"`
				Suppressions []struct {
					Kind          string `json:"kind"`
					Justification string `json:"justification"`
				} `json:"suppressions"`
			} `json:"results"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(b.Bytes(), &doc); err != nil {
		t.Fatalf("%v\n%s", err, b.String())
	}
	if doc.Version != "2.1.0" || len(doc.Runs) != 3 {
		t.Fatalf("version %q, %d runs", doc.Version, len(doc.Runs))
	}
	rules, vulns, secrets := doc.Runs[0], doc.Runs[1], doc.Runs[2]
	if secrets.AutomationDetails.ID != "tenon-audit/secrets/" || len(secrets.Results) != 0 {
		t.Errorf("a clean check still has its run, to close old alerts: %+v", secrets)
	}
	if !strings.Contains(b.String(), `"results": []`) {
		t.Error("an empty run has no results array")
	}
	if rules.Tool.Driver.Name != "tenon audit" || rules.Tool.Driver.Version != "v0.7.0" || rules.AutomationDetails.ID != "tenon-audit/rules/" {
		t.Errorf("run %+v", rules.Tool)
	}
	if len(rules.Tool.Driver.Rules) != 2 || len(rules.Results) != 2 {
		t.Errorf("rules run: %+v", rules)
	}
	r := rules.Results[0]
	if r.RuleID != "tls-insecure" || r.Level != "error" || r.Locations[0].PhysicalLocation.ArtifactLocation.URI != "main.go" || r.Locations[0].PhysicalLocation.Region.StartLine != 12 {
		t.Errorf("result %+v", r)
	}
	if s := rules.Results[1].Suppressions; len(s) != 1 || s[0].Kind != "inSource" || s[0].Justification != "fixture" {
		t.Errorf("suppression %+v", s)
	}
	v := vulns.Results[0]
	if v.Level != "warning" || v.Locations[0].PhysicalLocation.ArtifactLocation.URI != "go.mod" || v.Locations[0].PhysicalLocation.Region.StartLine != 1 {
		t.Errorf("finding without a place: %+v", v)
	}
}
