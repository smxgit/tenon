package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// notTyped reports whether a file of a step is not typed by the reader:
// generated files, and the site's own tests of the step.
func notTyped(name string) bool {
	return strings.HasSuffix(name, "_templ.go") || name == "zz_tenon_gen.go" || name == "go.sum" ||
		name == "step_test.go" || name == "snapshot_test.go"
}

// stepFiles returns the files of a step, by path relative to it.
func stepFiles(site fs.FS, step string) (map[string][]byte, error) {
	dir := "code/tutorial/step" + step
	files := map[string][]byte{}
	err := fs.WalkDir(site, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, dir+"/")
		if notTyped(path.Base(rel)) {
			return nil
		}
		files[rel], err = fs.ReadFile(site, p)
		return err
	})
	return files, err
}

// steps returns the numbers of the tutorial's steps, in order: "01", "02"…
func steps(site fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(site, "code/tutorial")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if n, ok := strings.CutPrefix(e.Name(), "step"); ok && e.IsDir() {
			out = append(out, n)
		}
	}
	return out, nil
}

// TutorialChanges returns, for each step after the first, the files the
// reader adds or changes from the step before, sorted.
func TutorialChanges(site fs.FS) (map[string][]string, error) {
	nums, err := steps(site)
	if err != nil {
		return nil, err
	}
	changes := map[string][]string{}
	for i := 1; i < len(nums); i++ {
		prev, err := stepFiles(site, nums[i-1])
		if err != nil {
			return nil, err
		}
		cur, err := stepFiles(site, nums[i])
		if err != nil {
			return nil, err
		}
		for p, b := range cur {
			if old, ok := prev[p]; !ok || !bytes.Equal(old, b) {
				changes[nums[i]] = append(changes[nums[i]], p)
			}
		}
		slices.Sort(changes[nums[i]])
	}
	return changes, nil
}

// UnshownChanges returns a message for each file a step changes that its
// English page (tutorial/NN-*.md) does not include.
func UnshownChanges(site fs.FS) ([]string, error) {
	changes, err := TutorialChanges(site)
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, n := range slices.Sorted(maps.Keys(changes)) {
		pages, _ := fs.Glob(site, "tutorial/"+n+"-*.md")
		if len(pages) != 1 {
			missing = append(missing, fmt.Sprintf("step %s: no page tutorial/%s-*.md", n, n))
			continue
		}
		page, err := fs.ReadFile(site, pages[0])
		if err != nil {
			return nil, err
		}
		for _, f := range changes[n] {
			re := regexp.MustCompile(regexp.QuoteMeta("@/code/tutorial/step"+n+"/"+f) + `([#{\s]|-->|$)`)
			if !re.Match(page) {
				missing = append(missing, fmt.Sprintf("%s does not show step%s/%s, which the step changes", pages[0], n, f))
			}
		}
	}
	return missing, nil
}

// importBlock matches a file's package line and imports.
var importBlock = regexp.MustCompile(`(?s)^.*?\n(import \([^)]*\)|import "[^"]*")`)

// PartialStarts returns a message for each page, English or French, whose
// first include of a file is a region when the reader cannot fill in the
// rest: the file is new in the step, or it is a templ file whose imports
// change (an editor adds Go imports, not templ ones). Such a file is first
// shown whole, or from its #head region (package line and imports).
func PartialStarts(site fs.FS) ([]string, error) {
	nums, err := steps(site)
	if err != nil {
		return nil, err
	}
	var out []string
	for i := 1; i < len(nums); i++ {
		n := nums[i]
		prev, err := stepFiles(site, nums[i-1])
		if err != nil {
			return nil, err
		}
		cur, err := stepFiles(site, n)
		if err != nil {
			return nil, err
		}
		var pages []string
		for _, dir := range []string{"tutorial/", "fr/tutorial/"} {
			p, _ := fs.Glob(site, dir+n+"-*.md")
			pages = append(pages, p...)
		}
		for _, page := range pages {
			text, err := fs.ReadFile(site, page)
			if err != nil {
				return nil, err
			}
			for _, f := range slices.Sorted(maps.Keys(cur)) {
				old, existed := prev[f]
				whole := !existed
				if existed && strings.HasSuffix(f, ".templ") {
					whole = string(importBlock.Find(old)) != string(importBlock.Find(cur[f]))
				}
				if !whole {
					continue
				}
				re := regexp.MustCompile(regexp.QuoteMeta("@/code/tutorial/step"+n+"/"+f) + `(#([\w-]+))?`)
				m := re.FindSubmatch(text)
				if m != nil && len(m[2]) > 0 && string(m[2]) != "head" {
					out = append(out, fmt.Sprintf("%s first shows step%s/%s from region #%s, not whole", page, n, f, m[2]))
				}
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// include matches a code include line: <<< @/code/….
var include = regexp.MustCompile(`(?m)^<<< (@/code/\S+?)(\{\w+\})?$`)

// IncludeDrift compares each English page of guide/, go/ and tutorial/
// with its French page: a French page must exist and include the same
// code, as many times. It returns one message per difference.
func IncludeDrift(site fs.FS) ([]string, error) {
	var out []string
	for _, dir := range []string{"guide", "go", "tutorial"} {
		pages, _ := fs.Glob(site, dir+"/*.md")
		for _, page := range pages {
			en, err := fs.ReadFile(site, page)
			if err != nil {
				return nil, err
			}
			fr, err := fs.ReadFile(site, "fr/"+page)
			if err != nil {
				out = append(out, "fr/"+page+" is missing")
				continue
			}
			count := map[string]int{}
			for _, m := range include.FindAllSubmatch(en, -1) {
				count[string(m[1])]++
			}
			for _, m := range include.FindAllSubmatch(fr, -1) {
				count[string(m[1])]--
			}
			for _, inc := range slices.Sorted(maps.Keys(count)) {
				switch n := count[inc]; {
				case n > 0:
					out = append(out, fmt.Sprintf("fr/%s lacks <<< %s", page, inc))
				case n < 0:
					out = append(out, fmt.Sprintf("fr/%s has an extra <<< %s", page, inc))
				}
			}
		}
	}
	slices.Sort(out)
	return out, nil
}
