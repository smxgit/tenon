package audit

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"slices"
)

// SARIF writes the findings as a SARIF 2.1.0 log: one run per check that
// ran, in the order of checks, each with its own automation category so
// that code scanning keeps them apart and closes the alerts of a check
// that no longer finds them. Allowed findings carry an in-source
// suppression with their reason; a finding without a place points at
// go.mod.
func SARIF(w io.Writer, checks []string, findings []Finding, version string) error {
	type (
		location struct {
			PhysicalLocation struct {
				ArtifactLocation struct {
					URI string `json:"uri"`
				} `json:"artifactLocation"`
				Region struct {
					StartLine int `json:"startLine"`
				} `json:"region"`
			} `json:"physicalLocation"`
		}
		text struct {
			Text string `json:"text"`
		}
		suppression struct {
			Kind          string `json:"kind"`
			Justification string `json:"justification"`
		}
		result struct {
			RuleID       string        `json:"ruleId"`
			Level        string        `json:"level"`
			Message      text          `json:"message"`
			Locations    []location    `json:"locations"`
			Suppressions []suppression `json:"suppressions,omitempty"`
		}
		rule struct {
			ID               string `json:"id"`
			ShortDescription text   `json:"shortDescription"`
		}
		run struct {
			Tool struct {
				Driver struct {
					Name           string `json:"name"`
					Version        string `json:"version,omitempty"`
					InformationURI string `json:"informationUri"`
					Rules          []rule `json:"rules"`
				} `json:"driver"`
			} `json:"tool"`
			AutomationDetails struct {
				ID string `json:"id"`
			} `json:"automationDetails"`
			Results []result `json:"results"`
		}
	)
	runs := []*run{}
	byCheck := map[string]*run{}
	add := func(check string) *run {
		r, ok := byCheck[check]
		if !ok {
			r = &run{Results: []result{}}
			r.Tool.Driver.Name = "tenon audit"
			r.Tool.Driver.Version = version
			r.Tool.Driver.InformationURI = "https://github.com/smxgit/tenon"
			r.Tool.Driver.Rules = []rule{}
			r.AutomationDetails.ID = "tenon-audit/" + check + "/"
			byCheck[check] = r
			runs = append(runs, r)
		}
		return r
	}
	for _, c := range checks {
		add(c)
	}
	for _, f := range findings {
		r := add(f.Check)
		if !slices.ContainsFunc(r.Tool.Driver.Rules, func(x rule) bool { return x.ID == f.Rule }) {
			r.Tool.Driver.Rules = append(r.Tool.Driver.Rules, rule{ID: f.Rule, ShortDescription: text{f.Check + ": " + f.Rule}})
		}
		res := result{RuleID: f.Rule, Level: "warning", Message: text{f.Message}}
		if f.Blocking {
			res.Level = "error"
		}
		var loc location
		loc.PhysicalLocation.ArtifactLocation.URI = cmp.Or(f.File, "go.mod")
		loc.PhysicalLocation.Region.StartLine = max(f.Line, 1)
		res.Locations = []location{loc}
		if f.Allowed != "" {
			res.Suppressions = []suppression{{Kind: "inSource", Justification: f.Allowed}}
		}
		r.Results = append(r.Results, res)
	}
	return json.MarshalWrite(w, struct {
		Schema  string `json:"$schema"`
		Version string `json:"version"`
		Runs    []*run `json:"runs"`
	}{"https://json.schemastore.org/sarif-2.1.0.json", "2.1.0", runs}, jsontext.WithIndent("  "))
}
