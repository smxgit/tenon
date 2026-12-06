package audit

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// Allow is an exception: //tenon:allow <rule> <reason>, on the line of a
// finding or the line above.
type Allow struct {
	Rule, Reason string
	File         string
	Line         int
}

const allowPrefix = "//tenon:allow"

// Allows reads the exceptions in the comments of files. A malformed one
// (no rule, an unknown rule, no reason) is a blocking finding.
func Allows(fset *token.FileSet, files []*ast.File, known []string, root string) ([]Allow, []Finding) {
	var allows []Allow
	var findings []Finding
	for _, f := range files {
		for _, g := range f.Comments {
			for _, c := range g.List {
				rest, ok := strings.CutPrefix(c.Text, allowPrefix)
				if !ok || rest != "" && rest[0] != ' ' && rest[0] != '\t' {
					continue
				}
				file, line := place(fset, root, c.Pos())
				bad := func(format string, args ...any) {
					findings = append(findings, Finding{Check: "rules", Rule: "allow", File: file, Line: line,
						Message: fmt.Sprintf(format, args...), Blocking: true})
				}
				fields := strings.Fields(rest)
				switch {
				case len(fields) == 0:
					bad("%s names no rule: write %s <rule> <reason>", allowPrefix, allowPrefix)
				case !slices.Contains(known, fields[0]):
					bad("%s: unknown rule %q, want one of %s", allowPrefix, fields[0], strings.Join(known, ", "))
				case len(fields) == 1:
					bad("%s %s needs a reason", allowPrefix, fields[0])
				default:
					allows = append(allows, Allow{Rule: fields[0], Reason: strings.Join(fields[1:], " "), File: file, Line: line})
				}
			}
		}
	}
	return allows, findings
}

// Apply marks the findings an exception covers: same file and rule, on
// the finding's line or the line above.
func Apply(fs []Finding, allows []Allow) []Finding {
	out := slices.Clone(fs)
	for i, f := range out {
		for _, a := range allows {
			if a.Rule == f.Rule && a.File == f.File && (a.Line == f.Line || a.Line == f.Line-1) {
				out[i].Allowed = a.Reason
				break
			}
		}
	}
	return out
}
