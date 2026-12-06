package audit

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestClassify(t *testing.T) {
	files, _ := filepath.Glob("testdata/licenses/*")
	if len(files) < 12 {
		t.Fatalf("%d fixtures", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := Classify(b), []string{filepath.Base(f)}; !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", f, got, want)
		}
	}
	mit, _ := os.ReadFile("testdata/licenses/MIT")
	apache, _ := os.ReadFile("testdata/licenses/Apache-2.0")
	if got := Classify(append(append(mit, '\n'), apache...)); !slices.Equal(got, []string{"Apache-2.0", "MIT"}) {
		t.Errorf("MIT and Apache in one file: %v", got)
	}
	if got := Classify([]byte("Licensed under the Apache License, Version 2.0 (the \"License\");")); !slices.Equal(got, []string{"Apache-2.0"}) {
		t.Errorf("Apache header: %v", got)
	}
	if got := Classify([]byte("all rights reserved")); got != nil {
		t.Errorf("unknown: %v", got)
	}
}

func FuzzClassify(f *testing.F) {
	b, _ := os.ReadFile("testdata/licenses/GPL-2.0")
	f.Add(b)
	f.Add([]byte("Permission is hereby granted"))
	f.Fuzz(func(t *testing.T, b []byte) { Classify(b) })
}

func TestLicensesDeny(t *testing.T) {
	mods := []modDir{
		{Path: "example.com/agpl", Version: "v1.0.0", Dir: "testdata/mods/agpl"},
		{Path: "example.com/dual", Version: "v1.0.0", Dir: "testdata/mods/dual"},
		{Path: "example.com/unknown", Version: "v1.0.0", Dir: "testdata/mods/unknown"},
		{Path: "example.com/mit", Version: "v1.0.0", Dir: "testdata/mods/mit"},
		{Path: "example.com/none", Version: "v1.0.0", Dir: "testdata/mods/none"},
		{Path: "example.com/missing", Version: "v1.0.0"},
	}
	got := map[string]Finding{}
	for _, f := range checkLicenses(mods, []string{"AGPL-3.0"}) {
		if f.Check != "licenses" {
			t.Errorf("check %q", f.Check)
		}
		got[strings.Fields(f.Message)[0]] = f
	}
	if f := got["example.com/agpl"]; !f.Blocking || f.Rule != "AGPL-3.0" {
		t.Errorf("agpl: %+v", f)
	}
	if _, ok := got["example.com/dual"]; ok {
		t.Errorf("dual MIT/AGPL blocks: %+v", got["example.com/dual"])
	}
	if _, ok := got["example.com/mit"]; ok {
		t.Error("mit reported")
	}
	for _, m := range []string{"example.com/unknown", "example.com/none", "example.com/missing"} {
		if f, ok := got[m]; !ok || f.Blocking || f.Rule != "unknown" {
			t.Errorf("%s: %+v, want a warning", m, f)
		}
	}
	// Without a deny list, only unknown licences are reported.
	for _, f := range checkLicenses(mods, nil) {
		if f.Blocking || f.Rule != "unknown" {
			t.Errorf("no deny list: %+v", f)
		}
	}
}

func TestLicensesLocalReplace(t *testing.T) {
	// testdata/cases requires Tenon through a local replace: skipped.
	fs, err := Licenses(context.Background(), "testdata/cases", []string{"Apache-2.0"})
	if err != nil || len(fs) != 0 {
		t.Errorf("%+v %v", fs, err)
	}
}

// TestDenyIDs: current SPDX identifiers (-only, -or-later) name the same
// licence as the classifier's; an unknown identifier is an error.
func TestDenyIDs(t *testing.T) {
	mods := []modDir{{Path: "example.com/agpl", Version: "v1.0.0", Dir: "testdata/mods/agpl"}}
	for _, deny := range [][]string{{"AGPL-3.0-only"}, {"AGPL-3.0-or-later"}, {"agpl-3.0"}} {
		if fs := checkLicenses(mods, deny); len(fs) != 1 || !fs[0].Blocking {
			t.Errorf("deny %v: %+v", deny, fs)
		}
	}
	if err := CheckDeny([]string{"MIT", "GPL-3.0-or-later"}); err != nil {
		t.Error(err)
	}
	if err := CheckDeny([]string{"AGPL3"}); err == nil || !strings.Contains(err.Error(), `"AGPL3"`) || !strings.Contains(err.Error(), "AGPL-3.0") {
		t.Errorf("unknown id: %v", err)
	}
}

func TestModuleLicenses(t *testing.T) {
	if got := ModuleLicenses("testdata/mods/dual"); !slices.Equal(got, []string{"AGPL-3.0", "MIT"}) {
		t.Errorf("dual: %v", got)
	}
	if got := ModuleLicenses("testdata/mods/none"); got != nil {
		t.Errorf("none: %v", got)
	}
	if got := ModuleLicenses("../.."); !slices.Equal(got, []string{"Apache-2.0"}) {
		t.Errorf("tenon: %v", got)
	}
}
