package oci

import (
	"maps"
	"testing"
)

func TestParseRef(t *testing.T) {
	for in, want := range map[string]Ref{
		"ghcr.io/a/b":                        {Registry: "ghcr.io", Repository: "a/b"},
		"localhost:5000/b":                   {Registry: "localhost:5000", Repository: "b"},
		"127.0.0.1:55000/x/y:v1":             {Registry: "127.0.0.1:55000", Repository: "x/y", Tag: "v1"},
		"b":                                  {Registry: "registry-1.docker.io", Repository: "library/b"},
		"b:tag":                              {Registry: "registry-1.docker.io", Repository: "library/b", Tag: "tag"},
		"acme/b":                             {Registry: "registry-1.docker.io", Repository: "acme/b"},
		"docker.io/acme/b":                   {Registry: "registry-1.docker.io", Repository: "acme/b"},
		"b@sha256:" + hex64:                  {Registry: "registry-1.docker.io", Repository: "library/b", Digest: "sha256:" + hex64},
		"gcr.io/d/s:nonroot@sha256:" + hex64: {Registry: "gcr.io", Repository: "d/s", Tag: "nonroot", Digest: "sha256:" + hex64},
	} {
		got, err := ParseRef(in)
		if err != nil || got != want {
			t.Errorf("ParseRef(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "UPPER/case", "a/b:", "a/b@sha256:short", "a//b", "a/b:t@x", "ghcr.io/"} {
		if r, err := ParseRef(in); err == nil {
			t.Errorf("ParseRef(%q) = %+v, want an error", in, r)
		}
	}
}

const hex64 = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseChallenge(t *testing.T) {
	scheme, params, err := parseChallenge(`Bearer realm="https://ghcr.io/token",service="ghcr.io",scope="repository:a/b:pull,push"`)
	want := map[string]string{"realm": "https://ghcr.io/token", "service": "ghcr.io", "scope": "repository:a/b:pull,push"}
	if err != nil || scheme != "bearer" || !maps.Equal(params, want) {
		t.Errorf("bearer: %q %v %v", scheme, params, err)
	}
	if scheme, _, err := parseChallenge(`Basic realm="Registry"`); err != nil || scheme != "basic" {
		t.Errorf("basic: %q %v", scheme, err)
	}
	for _, in := range []string{"", `Bearer realm="unterminated`, `Bearer =x`} {
		if _, _, err := parseChallenge(in); err == nil {
			t.Errorf("parseChallenge(%q): no error", in)
		}
	}
}

func FuzzParseRef(f *testing.F) {
	for _, s := range []string{"ghcr.io/a/b:v1", "b@sha256:" + hex64, "localhost:5000/x", ":", "@"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if r, err := ParseRef(s); err == nil && (r.Registry == "" || r.Repository == "") {
			t.Fatalf("ParseRef(%q) = %+v", s, r)
		}
	})
}

func FuzzParseChallenge(f *testing.F) {
	for _, s := range []string{`Bearer realm="r",service="s"`, `Basic realm="x"`, `Bearer a=b, c="d,e"`, `"`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { parseChallenge(s) })
}
