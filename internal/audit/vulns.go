package audit

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strings"
)

// GovulncheckVersion is the govulncheck tenon audit runs.
const GovulncheckVersion = "v1.10.0"

// govulncheck's JSON stream, the parts the audit reads.
type (
	vulnMessage struct {
		OSV     *vulnOSV     `json:"osv"`
		Finding *vulnFinding `json:"finding"`
	}
	vulnOSV struct {
		ID      string `json:"id"`
		Summary string `json:"summary"`
	}
	vulnFinding struct {
		OSV          string      `json:"osv"`
		FixedVersion string      `json:"fixed_version"`
		Trace        []vulnFrame `json:"trace"`
	}
	vulnFrame struct {
		Module   string `json:"module"`
		Version  string `json:"version"`
		Package  string `json:"package"`
		Function string `json:"function"`
		Receiver string `json:"receiver"`
	}
)

// ParseGovulncheck reads the output of govulncheck -format json: one
// finding per OSV ID, reachable when a trace reaches a vulnerable function.
// failOn is reachable, any or never, as audit.vulns.fail-on.
func ParseGovulncheck(r io.Reader, failOn string) ([]Finding, error) {
	dec := jsontext.NewDecoder(r)
	summaries := map[string]string{}
	type vuln struct {
		module, version, fixed string
		reached                []vulnFrame
	}
	vulns := map[string]*vuln{}
	var order []string
	for {
		var m vulnMessage
		err := json.UnmarshalDecode(dec, &m)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("govulncheck output: %w", err)
		}
		if m.OSV != nil {
			summaries[m.OSV.ID] = m.OSV.Summary
		}
		f := m.Finding
		if f == nil || f.OSV == "" {
			continue
		}
		v, ok := vulns[f.OSV]
		if !ok {
			v = &vuln{}
			vulns[f.OSV] = v
			order = append(order, f.OSV)
		}
		v.fixed = cmp.Or(v.fixed, f.FixedVersion)
		if len(f.Trace) > 0 {
			v.module, v.version = cmp.Or(v.module, f.Trace[0].Module), cmp.Or(v.version, f.Trace[0].Version)
			if f.Trace[0].Function != "" && v.reached == nil {
				v.reached = f.Trace
			}
		}
	}
	var out []Finding
	for _, id := range order {
		v := vulns[id]
		var b strings.Builder
		b.WriteString(cmp.Or(summaries[id], id))
		if v.module != "" {
			fmt.Fprintf(&b, " (%s %s", v.module, v.version)
			if v.fixed != "" {
				fmt.Fprintf(&b, ", fixed in %s", v.fixed)
			}
			b.WriteString(")")
		}
		reachable := v.reached != nil
		if reachable {
			frames := make([]string, 0, len(v.reached))
			for _, fr := range slices.Backward(v.reached) {
				frames = append(frames, frameName(fr))
			}
			fmt.Fprintf(&b, ": reachable, %s", strings.Join(frames, " → "))
		} else {
			b.WriteString(": not reached by the application's code")
		}
		out = append(out, Finding{
			Check: "vulns", Rule: id, Message: b.String(),
			Blocking: failOn == "any" || failOn == "reachable" && reachable,
		})
	}
	return out, nil
}

func frameName(f vulnFrame) string {
	name := f.Function
	if f.Receiver != "" {
		name = f.Receiver + "." + name
	}
	if f.Package != "" {
		name = f.Package + "." + name
	}
	return name
}

// Vulns runs govulncheck on the packages of the module in dir; db, when
// set, is the vulnerability database (-db).
func Vulns(ctx context.Context, dir, db, failOn string) ([]Finding, error) {
	args := []string{"run", "golang.org/x/vuln/cmd/govulncheck@" + GovulncheckVersion, "-format", "json"}
	if db != "" {
		args = append(args, "-db", db)
	}
	cmd := exec.CommandContext(ctx, "go", append(args, "./...")...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("govulncheck: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return ParseGovulncheck(bytes.NewReader(out), failOn)
}
