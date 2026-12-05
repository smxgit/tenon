package config

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// maxMatchDepth bounds the walk of recursive types.
const maxMatchDepth = 32

// matchEnv places in the tree every TENON_ variable that names a key of type
// t under prefix. Variables have no segment boundaries: TENON_DATASOURCE_MAX_CONNS
// is split into tokens (datasource, max, conns) and the tokens are matched
// against the field names of t, where a segment may span several tokens.
// List indexes and map keys take exactly one token. A variable matching two
// different keys is an error. The caller holds c.mu.
func (c *Config) matchEnv(t reflect.Type, prefix []string) error {
	var errs []string
	for _, e := range c.env {
		rest := strings.TrimPrefix(e.name, EnvPrefix)
		tokens := strings.Split(strings.ToLower(rest), "_")
		if slices.Contains(tokens, "") {
			continue
		}
		var paths [][]string
		for _, start := range consume(tokens, 0, prefix) {
			for _, p := range matchType(t, tokens[start:], 0) {
				paths = append(paths, slices.Concat(prefix, p))
			}
		}
		slices.SortFunc(paths, func(a, b []string) int { return strings.Compare(canonical(a), canonical(b)) })
		paths = slices.CompactFunc(paths, func(a, b []string) bool { return canonical(a) == canonical(b) })
		switch len(paths) {
		case 0:
			continue
		case 1:
			e.matched = true
			v := c.set(paths[0], e.value, e.origin, e.rank, false)
			if e.lenient {
				v.lenient = true
			}
		default:
			keys := make([]string, len(paths))
			for i, p := range paths {
				keys[i] = strings.Join(p, ".")
			}
			errs = append(errs, fmt.Sprintf("%s: ambiguous, matches %s", e.origin, strings.Join(keys, " and ")))
		}
	}
	if errs != nil {
		return fmt.Errorf("config: %s", strings.Join(errs, "; "))
	}
	return nil
}

// consume matches the literal segments segs against tokens from position
// start, each segment spanning one or more tokens, and returns every
// position where the match can end.
func consume(tokens []string, start int, segs []string) []int {
	if len(segs) == 0 {
		return []int{start}
	}
	want := canonSeg(segs[0])
	var out []int
	var acc strings.Builder
	for end := start; end < len(tokens); end++ {
		acc.WriteString(tokens[end])
		if !strings.HasPrefix(want, acc.String()) {
			break
		}
		if acc.String() == want {
			out = append(out, consume(tokens, end+1, segs[1:])...)
		}
	}
	return out
}

// matchType returns the key paths of type t that tokens can name, with the
// segments as written in the struct tags.
func matchType(t reflect.Type, tokens []string, depth int) [][]string {
	if depth > maxMatchDepth {
		return nil
	}
	if len(tokens) == 0 {
		if isLeaf(t) || (t.Kind() == reflect.Slice && isLeaf(t.Elem())) ||
			(t.Kind() == reflect.Pointer && isLeaf(t.Elem())) {
			return [][]string{{}}
		}
		return nil
	}
	if isLeaf(t) {
		return nil
	}
	switch t.Kind() {
	case reflect.Pointer:
		return matchType(t.Elem(), tokens, depth+1)
	case reflect.Struct:
		fs, err := fields(t)
		if err != nil {
			return nil // reported by the binder
		}
		var out [][]string
		for _, f := range fs {
			ft := t.Field(f.index).Type
			if f.inline {
				out = append(out, matchType(ft, tokens, depth+1)...)
				continue
			}
			for _, end := range consume(tokens, 0, f.segs) {
				for _, p := range matchType(ft, tokens[end:], depth+1) {
					out = append(out, slices.Concat(f.segs, p))
				}
			}
		}
		return out
	case reflect.Slice:
		i, err := strconv.Atoi(tokens[0])
		if err != nil || i < 0 || strconv.Itoa(i) != tokens[0] {
			return nil
		}
		return prepend(tokens[0], matchType(t.Elem(), tokens[1:], depth+1))
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return nil
		}
		return prepend(tokens[0], matchType(t.Elem(), tokens[1:], depth+1))
	}
	return nil
}

func prepend(seg string, paths [][]string) [][]string {
	for i, p := range paths {
		paths[i] = slices.Concat([]string{seg}, p)
	}
	return paths
}
