package oci

import (
	"errors"
	"fmt"
	"strings"
)

// Ref names an image in a registry: registry/repository[:tag][@digest].
type Ref struct {
	Registry, Repository, Tag, Digest string
}

// dockerHub is where names without a registry live.
const dockerHub = "registry-1.docker.io"

// String writes the reference back.
func (r Ref) String() string {
	s := r.Registry + "/" + r.Repository
	if r.Tag != "" {
		s += ":" + r.Tag
	}
	if r.Digest != "" {
		s += "@" + r.Digest
	}
	return s
}

// ParseRef reads an image reference as docker does: a first component
// with a dot, a colon or localhost is a registry, else the image is on
// Docker Hub, under library/ when it has one component.
func ParseRef(s string) (Ref, error) {
	bad := func(why string) (Ref, error) { return Ref{}, fmt.Errorf("image %q: %s", s, why) }
	var r Ref
	name := s
	if i := strings.IndexByte(name, '@'); i >= 0 {
		name, r.Digest = name[:i], name[i+1:]
		hexPart, ok := strings.CutPrefix(r.Digest, "sha256:")
		if !ok || len(hexPart) != 64 || strings.Trim(hexPart, "0123456789abcdef") != "" {
			return bad("want a digest sha256:<64 hex digits>")
		}
	}
	if i := strings.LastIndexByte(name, ':'); i > strings.LastIndexByte(name, '/') {
		name, r.Tag = name[:i], name[i+1:]
		if !validTag(r.Tag) {
			return bad("invalid tag")
		}
	}
	first, rest, ok := strings.Cut(name, "/")
	if ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		r.Registry, r.Repository = first, rest
	} else {
		r.Registry, r.Repository = dockerHub, name
	}
	if r.Registry == "docker.io" || r.Registry == "index.docker.io" {
		r.Registry = dockerHub
	}
	if r.Registry == dockerHub && !strings.Contains(r.Repository, "/") {
		r.Repository = "library/" + r.Repository
	}
	if err := validRepository(r.Repository); err != nil {
		return bad(err.Error())
	}
	return r, nil
}

func validTag(t string) bool {
	if t == "" || len(t) > 128 {
		return false
	}
	for i, c := range []byte(t) {
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || i > 0 && (c == '.' || c == '-')
		if !ok {
			return false
		}
	}
	return true
}

// validRepository checks path components of lowercase letters, digits and
// single separators.
func validRepository(repo string) error {
	if repo == "" {
		return errors.New("no repository")
	}
	for _, part := range strings.Split(repo, "/") {
		if part == "" {
			return errors.New("empty path component")
		}
		for i, c := range []byte(part) {
			alnum := c >= 'a' && c <= 'z' || c >= '0' && c <= '9'
			sep := c == '.' || c == '_' || c == '-'
			if !alnum && !sep || sep && (i == 0 || i == len(part)-1) {
				return errors.New("repository names use lowercase letters, digits, '.', '_' and '-'")
			}
		}
	}
	return nil
}
