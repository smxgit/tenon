// Package config loads layered configuration and binds it to typed structs.
//
// Sources are merged in a fixed order; the last one wins:
//
//  1. defaults declared with `default:"..."` struct tags
//  2. application.yaml and application.json
//  3. application-{profile}.yaml and .json, for each active profile in order
//  4. .env, then .env.{profile} (only when the dev profile is active, by default)
//  5. environment variables: TENON_DATASOURCE_URL sets datasource.url
//  6. mounted secret files ($CREDENTIALS_DIRECTORY, /run/secrets)
//  7. extra sources supplied by starters ([Options.Extra])
//  8. command-line arguments of the form --key=value
//
// The active profiles come from TENON_PROFILE, a comma-separated list.
// Values may reference environment variables or other keys with
// ${NAME} or ${NAME:default}; write $${ for a literal ${.
//
// Keys match regardless of case, dashes and underscores: max-conns,
// max_conns and maxConns are the same key. Environment variables carry no
// segment boundaries, so they are matched against the fields of the struct
// passed to [Bind].
//
// After wiring, [Config.CheckUnused] reports every key that no Bind or
// Lookup consumed, with the file and line that set it: a typo stops startup
// instead of being ignored.
package config

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
)

// ProfileVar is the environment variable that lists the active profiles.
const ProfileVar = "TENON_PROFILE"

// InspectVar is the environment variable that asks an application to
// describe itself instead of serving: tenon routes, tenon openapi and
// tenon config set it. Like ProfileVar, it is not a configuration key.
const InspectVar = "TENON_INSPECT"

// reservedVar reports a TENON_ variable that is not a configuration key:
// TENON_MIGRATE is read by tenon, for package data, TENON_EDITOR by tenon
// dev, for the links of the Dev UI, and TENON_DEV_SOCKET, set by tenon dev,
// by dev builds to send it events.
func reservedVar(k string) bool {
	switch k {
	case ProfileVar, InspectVar, "TENON_MIGRATE", "TENON_EDITOR", "TENON_DEV_SOCKET":
		return true
	}
	return false
}

// EnvPrefix starts every environment variable that sets a configuration key.
const EnvPrefix = "TENON_"

// Source supplies configuration entries. Starters implement it to read from
// a secret manager or any remote store.
type Source interface {
	// Name identifies the source in errors.
	Name() string
	// Load returns the entries. Keys are dotted paths such as
	// "datasource.url".
	Load(ctx context.Context) ([]Entry, error)
}

// Entry is one key/value pair supplied by a [Source].
type Entry struct {
	// Key is a dotted path, such as "datasource.url" or "hosts.0".
	Key string
	// Value is the raw text; it is converted when bound.
	Value string
	// Origin says where the value came from, for error messages. If empty,
	// the source name is used.
	Origin string
}

// DotEnvMode controls when .env files are read.
type DotEnvMode int

const (
	// DotEnvDev reads .env files only when the dev profile is active.
	DotEnvDev DotEnvMode = iota
	// DotEnvAlways reads .env files whatever the profiles.
	DotEnvAlways
	// DotEnvNever never reads .env files.
	DotEnvNever
)

// Options configures [Load]. The zero value reads from the process: working
// directory, environment and arguments.
type Options struct {
	// Profiles are the active profiles, in order. If nil, they come from
	// the TENON_PROFILE variable of Env.
	Profiles []string
	// FS holds application.yaml, profile files and .env files. If nil, the
	// working directory is used. Pass an embed.FS to ship configuration in
	// the binary.
	FS fs.FS
	// Env is the environment, as KEY=value strings. If nil, os.Environ().
	Env []string
	// Args are the command-line arguments. If nil, os.Args[1:]. Only
	// arguments of the form --key=value are read; "--" ends them.
	Args []string
	// DotEnv says when .env files are read.
	DotEnv DotEnvMode
	// DotEnvFS holds the .env files. If nil, FS is used. With the
	// configuration embedded in the binary, set it to the working
	// directory: .env holds local values and is never committed.
	DotEnvFS fs.FS
	// SecretDirs are directories of mounted secret files, one value per
	// file. If nil, $CREDENTIALS_DIRECTORY and /run/secrets are used when
	// they exist. Pass an empty, non-nil slice to read none.
	SecretDirs []string
	// Extra are additional sources, applied after secret files and before
	// command-line arguments, in order.
	Extra []Source
}

// Config is the merged configuration. It is safe for concurrent use, but it
// is meant to be read at startup only.
type Config struct {
	mu       sync.Mutex
	profiles []string
	tree     map[string]*value // canonical key → value
	env      []*envVar         // candidate TENON_ variables, in rank order
	vars     map[string]string // environment for ${} interpolation
	errs     []error
}

// value is one key of the merged tree.
type value struct {
	path    []string // segments as written in the source
	raw     string
	origin  string
	rank    int
	list    bool // marks a list: lower-ranked items were discarded
	secret  bool
	used    bool
	lenient bool // never reported as unknown (shared secret files)
}

// envVar is a TENON_ variable (or a secret file named like one) that has not
// been placed in the tree yet: that needs the target struct.
type envVar struct {
	name    string
	value   string
	origin  string
	rank    int
	matched bool
	lenient bool
}

// Load reads every source and merges them. It fails on unreadable or
// malformed files; unknown keys are detected later by [Config.CheckUnused].
func Load(ctx context.Context, opts Options) (*Config, error) {
	environ := opts.Env
	if environ == nil {
		environ = os.Environ()
	}
	env := make(map[string]string, len(environ))
	for _, kv := range environ {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			env[k] = v
		}
	}

	c := &Config{tree: make(map[string]*value), vars: make(map[string]string)}
	profiles, err := parseProfiles(opts.Profiles, env)
	if err != nil {
		return nil, err
	}
	c.profiles = profiles

	fsys := opts.FS
	if fsys == nil {
		fsys = os.DirFS(".")
	}
	rank := 0
	next := func() int { rank++; return rank }

	// 2, 3: application files.
	bases := []string{"application"}
	for _, p := range profiles {
		bases = append(bases, "application-"+p)
	}
	for _, base := range bases {
		if err := c.loadAppFiles(fsys, base, next()); err != nil {
			return nil, err
		}
	}

	// 4: .env files feed both interpolation and TENON_ keys.
	if opts.DotEnv == DotEnvAlways || (opts.DotEnv == DotEnvDev && slices.Contains(profiles, "dev")) {
		names := []string{".env"}
		for _, p := range profiles {
			names = append(names, ".env."+p)
		}
		dotfs := opts.DotEnvFS
		if dotfs == nil {
			dotfs = fsys
		}
		for _, name := range names {
			if err := c.loadDotEnv(dotfs, name, next()); err != nil {
				return nil, err
			}
		}
	}

	// 5: process environment.
	r := next()
	links := serviceLinkPrefixes(env)
	for _, k := range sortedKeys(env) {
		c.vars[k] = env[k]
		if strings.HasPrefix(k, EnvPrefix) && !reservedVar(k) && !isServiceLink(k, links) {
			c.env = append(c.env, &envVar{name: k, value: env[k], origin: "env " + k, rank: r})
		}
	}

	// 6: secret files.
	dirs := opts.SecretDirs
	if dirs == nil {
		if d := env["CREDENTIALS_DIRECTORY"]; d != "" {
			dirs = append(dirs, d)
		}
		dirs = append(dirs, "/run/secrets")
		dirs = slices.DeleteFunc(dirs, func(d string) bool {
			fi, err := os.Stat(d)
			return err != nil || !fi.IsDir()
		})
	}
	for _, d := range dirs {
		if err := c.loadSecretDir(d, next()); err != nil {
			return nil, err
		}
	}

	// 7: extra sources.
	for _, s := range opts.Extra {
		entries, err := s.Load(ctx)
		if err != nil {
			return nil, fmt.Errorf("config: source %s: %w", s.Name(), err)
		}
		r := next()
		for _, e := range entries {
			origin := cmp.Or(e.Origin, s.Name())
			if err := c.setKey(e.Key, e.Value, origin, r); err != nil {
				return nil, err
			}
		}
	}

	// 8: command line.
	args := opts.Args
	if args == nil && len(os.Args) > 1 {
		args = os.Args[1:]
	}
	r = next()
	for _, a := range args {
		if a == "--" {
			break
		}
		body, ok := strings.CutPrefix(a, "--")
		if !ok {
			continue
		}
		k, v, ok := strings.Cut(body, "=")
		if !ok {
			continue
		}
		if err := c.setKey(k, v, "flag --"+k, r); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// serviceLinkPrefixes returns every P for which P_SERVICE_HOST is set.
// Kubernetes injects such variables for each Service of the namespace, and a
// Service named tenon-x yields TENON_X_... variables that are not
// configuration.
func serviceLinkPrefixes(env map[string]string) map[string]bool {
	out := make(map[string]bool)
	for k := range env {
		if p, ok := strings.CutSuffix(k, "_SERVICE_HOST"); ok && p != "" {
			out[p] = true
		}
	}
	return out
}

// isServiceLink reports whether name is one of the variables injected for a
// Service whose P_SERVICE_HOST is present: P_SERVICE_HOST, P_SERVICE_PORT,
// P_SERVICE_PORT_<name>, P_PORT and P_PORT_<port>_<proto>[_ADDR|_PORT|_PROTO].
// Requiring the companion P_SERVICE_HOST keeps typos such as
// TENON_SERVR_PORT reported as unknown.
func isServiceLink(name string, prefixes map[string]bool) bool {
	for i := len(name) - 1; i > 0; i-- {
		if name[i] != '_' || !prefixes[name[:i]] {
			continue
		}
		rest := name[i+1:]
		if rest == "SERVICE_HOST" || rest == "SERVICE_PORT" || rest == "PORT" ||
			strings.HasPrefix(rest, "SERVICE_PORT_") || strings.HasPrefix(rest, "PORT_") {
			return true
		}
	}
	return false
}

func parseProfiles(explicit []string, env map[string]string) ([]string, error) {
	list := explicit
	if list == nil {
		for p := range strings.SplitSeq(env[ProfileVar], ",") {
			if p = strings.TrimSpace(p); p != "" {
				list = append(list, p)
			}
		}
	}
	seen := make(map[string]bool)
	for _, p := range list {
		if !validProfile(p) {
			return nil, fmt.Errorf("config: invalid profile name %q: use letters, digits, '-' and '_'", p)
		}
		if seen[p] {
			return nil, fmt.Errorf("config: profile %q listed twice", p)
		}
		seen[p] = true
	}
	return slices.Clone(list), nil
}

func validProfile(p string) bool {
	if p == "" {
		return false
	}
	for _, r := range p {
		ok := r == '-' || r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return false
		}
	}
	return true
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// canonSeg folds a key segment: lower case, without '-' and '_'.
func canonSeg(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r != '-' && r != '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func canonical(path []string) string {
	segs := make([]string, len(path))
	for i, s := range path {
		segs[i] = canonSeg(s)
	}
	return strings.Join(segs, ".")
}

// splitKey splits a dotted key. The empty key is the root.
func splitKey(key string) ([]string, error) {
	if key == "" {
		return nil, nil
	}
	segs := strings.Split(key, ".")
	for _, s := range segs {
		if canonSeg(s) == "" {
			return nil, fmt.Errorf("config: invalid key %q: empty segment", key)
		}
	}
	return segs, nil
}

func (c *Config) setKey(key, raw, origin string, rank int) error {
	path, err := splitKey(key)
	if err != nil || path == nil {
		return fmt.Errorf("%s: invalid key %q", origin, key)
	}
	c.set(path, raw, origin, rank, false)
	return nil
}

// set stores a value unless a higher-ranked source already set the key. A
// value replaces everything lower-ranked sources set below its key: a list
// in a profile file replaces the whole base list, and a comma-separated
// variable replaces a YAML list.
func (c *Config) set(path []string, raw, origin string, rank int, list bool) *value {
	k := canonical(path)
	if old, ok := c.tree[k]; ok && old.rank > rank {
		return old
	}
	for key, v := range c.tree {
		if v.rank < rank && strings.HasPrefix(key, k+".") {
			delete(c.tree, key)
		}
	}
	v := &value{path: slices.Clone(path), raw: raw, origin: origin, rank: rank, list: list}
	c.tree[k] = v
	return v
}

// Profiles returns the active profiles, in order.
func (c *Config) Profiles() []string {
	return slices.Clone(c.profiles)
}

// Active reports whether profile is active.
func (c *Config) Active(profile string) bool {
	return slices.Contains(c.profiles, profile)
}

// Lookup returns the value of a dotted key, interpolated, and whether it is
// set. The key counts as used. Prefer [Bind] for anything typed.
func (c *Config) Lookup(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	path, err := splitKey(key)
	if err != nil || path == nil {
		return "", false
	}
	v := c.tree[canonical(path)]
	flat := strings.ReplaceAll(canonical(path), ".", "")
	for _, e := range c.env {
		if envFlat(e.name) == flat && (v == nil || e.rank > v.rank) {
			e.matched = true
			v = c.set(path, e.value, e.origin, e.rank, false)
		}
	}
	if v == nil || v.list {
		return "", false
	}
	v.used = true
	s, err := c.expand(v.raw, nil)
	if err != nil {
		c.errs = append(c.errs, fmt.Errorf("%s: %s: %w", v.origin, key, err))
		return v.raw, true
	}
	return s, true
}

func envFlat(name string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(name, EnvPrefix), "_", ""))
}

// Err returns the errors recorded by [Bind] and [Config.Lookup], joined, or
// nil.
func (c *Config) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errors.Join(c.errs...)
}

// CheckUnused returns an error naming every key that was set but never read
// by [Bind] or [Config.Lookup], with its origin. Call it once wiring is
// done. Files in secret directories are exempt: such directories are often
// shared between applications.
func (c *Config) CheckUnused() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var errs []error
	for _, k := range sortedKeys(c.tree) {
		v := c.tree[k]
		if !v.used && !v.lenient {
			errs = append(errs, &UnknownKeyError{Origin: v.origin, Key: strings.Join(v.path, ".")})
		}
	}
	for _, e := range c.env {
		if !e.matched && !e.lenient {
			errs = append(errs, &UnknownKeyError{Origin: e.origin, Var: e.name})
		}
	}
	return errors.Join(errs...)
}

// Resolved is a configuration key as [Config.Entries] reports it.
type Resolved struct {
	// Key is the dotted path.
	Key string
	// Value is the interpolated value, or "******" for a secret.
	Value string
	// Origin says which source set the value.
	Origin string
	// Secret reports whether the value is masked.
	Secret bool
}

// Entries returns every key set by a source, sorted, with secrets masked.
// Keys bound to a [Secret] field, and values read from secret files, are
// secrets. Call it after wiring for the masking to be complete.
func (c *Config) Entries() []Resolved {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []Resolved
	for _, k := range sortedKeys(c.tree) {
		v := c.tree[k]
		if v.list {
			continue
		}
		r := Resolved{Key: strings.Join(v.path, "."), Origin: v.origin, Secret: v.secret || v.lenient}
		if r.Secret {
			r.Value = mask
		} else if s, err := c.expand(v.raw, nil); err == nil {
			r.Value = s
		} else {
			r.Value = v.raw
		}
		out = append(out, r)
	}
	return out
}
