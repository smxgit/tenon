// Command gen writes the generated pages of the documentation site: the
// reference, from Tenon's catalog and the help of the tenon command, and
// the French stubs of the pages not translated yet.
//
//	cd site/code && go run ./gen          # write
//	cd site/code && go run ./gen -check   # exit 1 if a page is out of date
package main

import (
	"bytes"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

func main() {
	site := flag.String("site", "..", "the site directory")
	checkOnly := flag.Bool("check", false, "report the pages that are out of date, write nothing")
	flag.Parse()
	if *checkOnly {
		diffs, err := check(*site)
		if err != nil {
			fail(err)
		}
		for _, d := range diffs {
			fmt.Fprintf(os.Stderr, "%s is out of date: cd site/code && go run ./gen\n", d)
		}
		if len(diffs) > 0 {
			os.Exit(1)
		}
		return
	}
	files, remove, err := generate(*site)
	if err != nil {
		fail(err)
	}
	for _, p := range remove {
		if err := os.Remove(filepath.Join(*site, filepath.FromSlash(p))); err != nil {
			fail(err)
		}
	}
	for p, b := range files {
		dst := filepath.Join(*site, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			fail(err)
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			fail(err)
		}
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "gen:", err)
	os.Exit(1)
}

// generate returns every page gen writes, the stubs of untranslated pages
// included, and the stubs to remove.
func generate(site string) (map[string][]byte, []string, error) {
	help, cleanup, err := tenonHelp()
	if err != nil {
		return nil, nil, err
	}
	defer cleanup()
	files, err := Reference(help)
	if err != nil {
		return nil, nil, err
	}
	var ref []string
	for p := range files {
		ref = append(ref, p)
	}
	stubs, remove, err := Stubs(os.DirFS(site), ref...)
	if err != nil {
		return nil, nil, err
	}
	for p, b := range stubs {
		files[p] = b
	}
	return files, remove, nil
}

// check returns the generated pages that are missing or differ on disk.
func check(site string) ([]string, error) {
	files, remove, err := generate(site)
	if err != nil {
		return nil, err
	}
	diffs := slices.Clone(remove) // stubs of pages that are gone
	for p, b := range files {
		if old, err := os.ReadFile(filepath.Join(site, filepath.FromSlash(p))); err != nil || !bytes.Equal(old, b) {
			diffs = append(diffs, p)
		}
	}
	slices.Sort(diffs)
	return diffs, nil
}

// tenonHelp builds the tenon command of this checkout and returns a
// function that runs it.
func tenonHelp() (func(args ...string) (string, error), func(), error) {
	dir, err := os.MkdirTemp("", "tenon-gen")
	if err != nil {
		return nil, nil, err
	}
	bin := filepath.Join(dir, "tenon")
	if out, err := exec.Command("go", "build", "-o", bin, "github.com/smxgit/tenon/cmd/tenon").CombinedOutput(); err != nil {
		os.RemoveAll(dir)
		return nil, nil, fmt.Errorf("building tenon: %v\n%s", err, out)
	}
	run := func(args ...string) (string, error) {
		out, _ := exec.Command(bin, args...).CombinedOutput() // -h may exit non-zero
		if len(out) == 0 {
			return "", fmt.Errorf("tenon %s printed nothing", strings.Join(args, " "))
		}
		return string(out), nil
	}
	return run, func() { os.RemoveAll(dir) }, nil
}
