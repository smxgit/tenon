package audit

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// A licence is recognized by phrases of its SPDX text, compared after
// normalization: lower case, every run of non-alphanumeric characters
// turned into one space. One of any lists must be found whole, and none
// of none.
var licenseSigs = []struct {
	id   string
	any  [][]string
	none []string
}{
	{id: "MIT", any: [][]string{{"permission is hereby granted free of charge to any person obtaining a copy", "the above copyright notice and this permission notice shall be included"}}},
	{id: "Apache-2.0", any: [][]string{{"apache license version 2 0 january 2004"}, {"licensed under the apache license version 2 0"}}},
	{id: "BSD-3-Clause", any: [][]string{{"redistribution and use in source and binary forms with or without modification are permitted", "may be used to endorse or promote products derived from this software"}}},
	{id: "BSD-2-Clause", any: [][]string{{"redistribution and use in source and binary forms with or without modification are permitted"}},
		none: []string{"may be used to endorse or promote products derived from this software", "advertising materials"}},
	{id: "ISC", any: [][]string{
		{"permission to use copy modify and or distribute this software for any purpose with or without fee is hereby granted provided that the above copyright notice and this permission notice appear in all copies"},
		{"permission to use copy modify and distribute this software for any purpose with or without fee is hereby granted provided that the above copyright notice and this permission notice appear in all copies"},
	}},
	{id: "0BSD", any: [][]string{{"permission to use copy modify and or distribute this software for any purpose with or without fee is hereby granted"}},
		none: []string{"provided that the above copyright notice"}},
	{id: "MPL-2.0", any: [][]string{{"mozilla public license version 2 0"}, {"subject to the terms of the mozilla public license v 2 0"}}},
	{id: "Unlicense", any: [][]string{{"this is free and unencumbered software released into the public domain"}}},
	{id: "GPL-2.0", any: [][]string{{"gnu general public license version 2 june 1991"}}},
	{id: "GPL-3.0", any: [][]string{{"gnu general public license version 3 29 june 2007"}}},
	{id: "LGPL-2.1", any: [][]string{{"gnu lesser general public license version 2 1 february 1999"}}},
	{id: "LGPL-3.0", any: [][]string{{"gnu lesser general public license version 3 29 june 2007"}}},
	{id: "AGPL-3.0", any: [][]string{{"gnu affero general public license version 3 19 november 2007"}}},
}

func normalize(b []byte) string {
	var sb strings.Builder
	sb.Grow(len(b) + 2)
	sb.WriteByte(' ')
	space := true
	for _, r := range strings.ToValidUTF8(string(b), " ") {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			sb.WriteRune(unicode.ToLower(r))
			space = false
		} else if !space {
			sb.WriteByte(' ')
			space = true
		}
	}
	if !space {
		sb.WriteByte(' ')
	}
	return sb.String()
}

// Classify returns the SPDX identifiers of the licences found in text,
// sorted; nil when none is recognized.
func Classify(text []byte) []string {
	n := normalize(text)
	has := func(p string) bool { return strings.Contains(n, " "+p+" ") }
	var ids []string
	for _, s := range licenseSigs {
		if slices.ContainsFunc(s.none, has) {
			continue
		}
		if slices.ContainsFunc(s.any, func(all []string) bool { return !slices.ContainsFunc(all, func(p string) bool { return !has(p) }) }) {
			ids = append(ids, s.id)
		}
	}
	slices.Sort(ids)
	return ids
}

var licenseFile = regexp.MustCompile(`(?i)^(?:un)?licen[cs]e(?:[.\-_].*)?$|^(?i)copying(?:[.\-_].*)?$`)

// modDir is a module linked into the application, and where it is.
type modDir struct{ Path, Version, Dir string }

// Licenses checks the licences of the modules linked into the main
// packages of the module in dir (every package when it has none). A
// module replaced by a local directory is part of the project: skipped.
func Licenses(ctx context.Context, dir string, deny []string) ([]Finding, error) {
	all, err := goList(ctx, dir, "./...")
	if err != nil {
		return nil, err
	}
	var mains []string
	for _, p := range all {
		if p.Name == "main" {
			mains = append(mains, p.ImportPath)
		}
	}
	if len(mains) == 0 {
		mains = []string{"./..."}
	}
	deps, err := goList(ctx, dir, append([]string{"-deps"}, mains...)...)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var mods []modDir
	for _, p := range deps {
		m := p.Module
		if m == nil || m.Main || seen[m.Path] {
			continue
		}
		seen[m.Path] = true
		if m.Replace != nil && m.Replace.Version == "" {
			continue
		}
		mods = append(mods, modDir{Path: m.Path, Version: m.Version, Dir: m.Dir})
	}
	return checkLicenses(mods, deny), nil
}

// licenseID returns the classifier's identifier for an SPDX identifier:
// GPL-3.0-only, GPL-3.0-or-later and GPL-3.0+ are GPL-3.0; case is
// ignored. ok is false for a licence the classifier does not know.
func licenseID(id string) (string, bool) {
	base := strings.TrimSuffix(strings.TrimSuffix(strings.TrimSuffix(id, "+"), "-only"), "-or-later")
	for _, s := range licenseSigs {
		if strings.EqualFold(s.id, base) {
			return s.id, true
		}
	}
	return "", false
}

// CheckDeny reports the identifiers of audit.licenses.deny the
// classifier does not know: denying them would silently do nothing.
func CheckDeny(deny []string) error {
	var unknown []string
	for _, id := range deny {
		if _, ok := licenseID(id); !ok {
			unknown = append(unknown, strconv.Quote(id))
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	known := make([]string, len(licenseSigs))
	for i, s := range licenseSigs {
		known[i] = s.id
	}
	return fmt.Errorf("audit.licenses.deny: unknown licence %s; tenon audit recognizes %s (with -only, -or-later)", strings.Join(unknown, ", "), strings.Join(known, ", "))
}

// ModuleLicenses returns the sorted identifiers of the licences found in
// the licence files at the root of dir; nil when none is recognized.
func ModuleLicenses(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	ids, _ := classifyDir(dir, entries)
	return ids
}

// classifyDir classifies the licence files among entries of dir: the
// sorted licences found, and the names of the files read.
func classifyDir(dir string, entries []os.DirEntry) (ids, files []string) {
	for _, e := range entries {
		if e.IsDir() || !licenseFile.MatchString(e.Name()) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			continue
		}
		files = append(files, e.Name())
		for _, id := range Classify(b) {
			if !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	slices.Sort(ids)
	return ids, files
}

func checkLicenses(mods []modDir, deny []string) []Finding {
	var denied []string
	for _, id := range deny {
		if base, ok := licenseID(id); ok {
			denied = append(denied, base)
		}
	}
	deny = denied
	var out []Finding
	for _, m := range mods {
		name := strings.TrimSpace(m.Path + " " + m.Version)
		unknown := func(why string) {
			out = append(out, Finding{Check: "licenses", Rule: "unknown", Message: name + ": " + why + ", check its licence by hand"})
		}
		if m.Dir == "" {
			unknown("not downloaded (go mod download)")
			continue
		}
		entries, err := os.ReadDir(m.Dir)
		if err != nil {
			unknown(err.Error())
			continue
		}
		ids, files := classifyDir(m.Dir, entries)
		switch {
		case len(files) == 0:
			unknown("no licence file")
		case len(ids) == 0:
			unknown(fmt.Sprintf("no known licence in %s", strings.Join(files, ", ")))
		case len(deny) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(deny, id) }):
			slices.Sort(ids)
			out = append(out, Finding{Check: "licenses", Rule: strings.Join(ids, " OR "), Blocking: true,
				Message: name + ": " + strings.Join(ids, " OR ") + ", denied by audit.licenses.deny"})
		}
	}
	return out
}
