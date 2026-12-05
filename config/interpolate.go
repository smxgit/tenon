package config

import (
	"fmt"
	"slices"
	"strings"
)

// maxExpandDepth bounds nested references.
const maxExpandDepth = 32

// expand resolves ${NAME} and ${NAME:default} in raw. NAME is looked up in
// the environment (including .env files), then as a configuration key.
// $${ produces a literal ${. stack holds the keys being expanded, to detect
// cycles. The caller holds c.mu.
func (c *Config) expand(raw string, stack []string) (string, error) {
	if !strings.Contains(raw, "${") {
		return raw, nil
	}
	if len(stack) > maxExpandDepth {
		return "", fmt.Errorf("references nested deeper than %d levels", maxExpandDepth)
	}
	var b strings.Builder
	for i := 0; i < len(raw); {
		if strings.HasPrefix(raw[i:], "$${") {
			b.WriteString("${")
			i += 3
			continue
		}
		if !strings.HasPrefix(raw[i:], "${") {
			b.WriteByte(raw[i])
			i++
			continue
		}
		end := matchBrace(raw, i+2)
		if end < 0 {
			return "", fmt.Errorf("unterminated ${ in %q", raw)
		}
		expr := raw[i+2 : end]
		name, def, hasDef := strings.Cut(expr, ":")
		if name == "" {
			return "", fmt.Errorf("empty reference ${%s}", expr)
		}
		v, err := c.resolve(name, def, hasDef, stack)
		if err != nil {
			return "", err
		}
		b.WriteString(v)
		i = end + 1
	}
	return b.String(), nil
}

// matchBrace returns the index of the '}' closing the reference whose body
// starts at i, allowing nested ${...} in defaults, or -1.
func matchBrace(s string, i int) int {
	depth := 1
	for ; i < len(s); i++ {
		switch {
		case strings.HasPrefix(s[i:], "${"):
			depth++
			i++
		case s[i] == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (c *Config) resolve(name, def string, hasDef bool, stack []string) (string, error) {
	if v, ok := c.vars[name]; ok {
		return v, nil
	}
	if path, err := splitKey(name); err == nil && path != nil {
		k := canonical(path)
		if v, ok := c.tree[k]; ok && !v.list {
			if slices.Contains(stack, k) {
				return "", fmt.Errorf("reference cycle: %s -> %s", strings.Join(stack, " -> "), k)
			}
			v.used = true
			return c.expand(v.raw, append(slices.Clip(stack), k))
		}
	}
	if hasDef {
		return c.expand(def, stack)
	}
	return "", fmt.Errorf("undefined reference ${%s}", name)
}
