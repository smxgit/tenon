package oci

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/smxgit/tenon/internal/project"
)

// fakeRegistry is an in-memory registry that wants a bearer token, which
// its token endpoint gives for user:secret.
type fakeRegistry struct {
	mu        sync.Mutex
	blobs     map[string][]byte
	manifests map[string][2]string // ref or digest -> media type, body
	uploads   int
	srv       *httptest.Server
	// anonymous gives a token without credentials, as public registries
	// do for pulls; wrong credentials still fail.
	anonymous bool
	// referrers answers a manifest with a subject with OCI-Subject, as
	// registries with the referrers API do.
	referrers bool
	// puts counts manifest PUTs by reference.
	puts map[string]int
}

func newFakeRegistry(t *testing.T) *fakeRegistry {
	r := &fakeRegistry{blobs: map[string][]byte{}, manifests: map[string][2]string{}}
	r.srv = httptest.NewServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *fakeRegistry) serve(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if req.URL.Path == "/token" {
		u, p, ok := req.BasicAuth()
		if !ok && r.anonymous {
			fmt.Fprint(w, `{"token":"t0k"}`)
			return
		}
		if !ok || u != "user" || p != "secret" {
			http.Error(w, "bad credentials", 401)
			return
		}
		fmt.Fprint(w, `{"token":"t0k"}`)
		return
	}
	name, rest, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, "/v2/"), "/")
	name2, rest2, _ := strings.Cut(rest, "/")
	if name2 != "blobs" && name2 != "manifests" { // two-part repository names
		name, rest = name+"/"+name2, rest2
	}
	if req.Header.Get("Authorization") != "Bearer t0k" {
		w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm="%s/token",service="fake",scope="repository:%s:pull,push"`, r.srv.URL, name))
		http.Error(w, "unauthorized", 401)
		return
	}
	kind, ref, _ := strings.Cut(rest, "/")
	if strings.HasPrefix(rest, "referrers/") || name2 == "referrers" {
		kind, ref = "referrers", strings.TrimPrefix(rest, "referrers/")
		if name2 == "referrers" {
			name, ref = strings.TrimSuffix(name, "/referrers"), rest2
		}
	}
	switch {
	case kind == "referrers":
		if !r.referrers {
			http.Error(w, "404 page not found", 404)
			return
		}
		var found []map[string]any
		for d, m := range r.manifests {
			if !strings.HasPrefix(d, "sha256:") {
				continue
			}
			var mf struct {
				ArtifactType string `json:"artifactType"`
				Subject      *struct {
					Digest string `json:"digest"`
				} `json:"subject"`
			}
			if json.Unmarshal([]byte(m[1]), &mf) == nil && mf.Subject != nil && mf.Subject.Digest == ref {
				found = append(found, map[string]any{"mediaType": m[0], "digest": d, "size": len(m[1]), "artifactType": mf.ArtifactType})
			}
		}
		w.Header().Set("Content-Type", MediaTypeIndex)
		json.MarshalWrite(w, map[string]any{"schemaVersion": 2, "mediaType": MediaTypeIndex, "manifests": found})
	case kind == "blobs" && ref == "uploads/" && req.Method == "POST":
		r.uploads++
		w.Header().Set("Location", fmt.Sprintf("/v2/%s/blobs/uploads/u%d?state=x", name, r.uploads))
		w.WriteHeader(202)
	case kind == "blobs" && strings.HasPrefix(ref, "uploads/") && req.Method == "PUT":
		b, _ := io.ReadAll(req.Body)
		d := req.URL.Query().Get("digest")
		if Digest(b) != d || req.URL.Query().Get("state") != "x" {
			http.Error(w, "digest mismatch", 400)
			return
		}
		r.blobs[d] = b
		w.WriteHeader(201)
	case kind == "blobs":
		b, ok := r.blobs[ref]
		if !ok {
			http.Error(w, "unknown blob", 404)
			return
		}
		if req.Method == "GET" {
			w.Write(b)
		}
	case kind == "manifests" && req.Method == "PUT":
		b, _ := io.ReadAll(req.Body)
		m := [2]string{req.Header.Get("Content-Type"), string(b)}
		r.manifests[ref], r.manifests[Digest(b)] = m, m
		if r.puts == nil {
			r.puts = map[string]int{}
		}
		r.puts[ref]++
		if r.referrers && strings.Contains(string(b), `"subject"`) {
			w.Header().Set("OCI-Subject", "sha256:whatever")
		}
		w.WriteHeader(201)
	case kind == "manifests":
		m, ok := r.manifests[ref]
		if !ok {
			http.Error(w, "unknown manifest", 404)
			return
		}
		w.Header().Set("Content-Type", m[0])
		w.Header().Set("Docker-Content-Digest", Digest([]byte(m[1])))
		io.WriteString(w, m[1])
	default:
		http.Error(w, "not found", 404)
	}
}

func twoImages(t *testing.T) (Blob, []Image) {
	t.Helper()
	var imgs []Image
	for _, tg := range []project.Target{{OS: "linux", Arch: "amd64"}, {OS: "linux", Arch: "arm", Variant: "v7"}} {
		s := spec()
		s.Binary = []byte("binary for " + tg.String())
		img, err := Build(s, tg)
		if err != nil {
			t.Fatal(err)
		}
		imgs = append(imgs, img)
	}
	return Index(imgs), imgs
}

func TestPushPull(t *testing.T) {
	reg := newFakeRegistry(t)
	host := strings.TrimPrefix(reg.srv.URL, "http://")
	ref, err := ParseRef(host + "/acme/shop")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("OCI_USERNAME", "user")
	t.Setenv("OCI_PASSWORD", "secret")
	c := NewPushClient(ref.Registry)
	idx, imgs := twoImages(t)
	if err := c.Push(context.Background(), ref, idx, imgs, []string{"v1.2.0", "latest"}); err != nil {
		t.Fatal(err)
	}
	if reg.manifests["latest"][1] != string(idx.Data) || reg.manifests["v1.2.0"][0] != MediaTypeIndex {
		t.Fatalf("tags: %v", reg.manifests["latest"])
	}
	uploads := reg.uploads
	if err := c.Push(context.Background(), ref, idx, imgs, []string{"v1.2.0"}); err != nil || reg.uploads != uploads {
		t.Errorf("second push uploaded %d blobs again (%v)", reg.uploads-uploads, err)
	}
	ref.Tag = "v1.2.0"
	got, err := c.Pull(context.Background(), ref, project.Target{OS: "linux", Arch: "arm", Variant: "v7"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Manifest.Digest != imgs[1].Manifest.Digest || got.Config.Digest != imgs[1].Config.Digest || got.Layers[0].Digest != imgs[1].Layers[0].Digest {
		t.Errorf("pulled %+v", got.Manifest.Digest)
	}
	if _, err := c.Pull(context.Background(), ref, project.Target{OS: "linux", Arch: "s390x"}); err == nil || !strings.Contains(err.Error(), "linux/s390x") {
		t.Errorf("absent platform: %v", err)
	}
	reg.blobs[imgs[0].Layers[0].Digest] = []byte("tampered")
	if _, err := c.Pull(context.Background(), ref, project.Target{OS: "linux", Arch: "amd64"}); err == nil || !strings.Contains(err.Error(), "digest") {
		t.Errorf("tampered layer: %v", err)
	}
}

func TestCredentialsFromDockerConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DOCKER_CONFIG", "")
	t.Setenv("OCI_USERNAME", "")
	t.Setenv("OCI_PASSWORD", "")
	os.MkdirAll(home+"/.docker", 0o700)
	auth := base64.StdEncoding.EncodeToString([]byte("me:pw"))
	os.WriteFile(home+"/.docker/config.json", []byte(`{"auths":{"ghcr.io":{"auth":"`+auth+`"},"https://index.docker.io/v1/":{"auth":"`+auth+`"}}}`), 0o600)
	if c := NewClient("ghcr.io"); c.Username != "me" || c.Password != "pw" {
		t.Errorf("ghcr.io: %q %q", c.Username, c.Password)
	}
	if c := NewClient("registry-1.docker.io"); c.Username != "me" {
		t.Errorf("docker hub: %q", c.Username)
	}
	if c := NewClient("quay.io"); c.Username != "" {
		t.Errorf("quay.io: %q", c.Username)
	}
}

func TestRealRegistry(t *testing.T) {
	host := os.Getenv("TENON_TEST_REGISTRY")
	if host == "" {
		t.Skip("TENON_TEST_REGISTRY is not set")
	}
	ref, err := ParseRef(host + "/tenon-test/shop")
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(ref.Registry)
	idx, imgs := twoImages(t)
	if err := c.Push(context.Background(), ref, idx, imgs, []string{"test"}); err != nil {
		t.Fatal(err)
	}
	ref.Tag = "test"
	got, err := c.Pull(context.Background(), ref, project.Target{OS: "linux", Arch: "amd64"})
	if err != nil || got.Manifest.Digest != imgs[0].Manifest.Digest {
		t.Fatalf("pull: %v", err)
	}
	sbom := NewReferrer("application/vnd.cyclonedx+json", "application/vnd.cyclonedx+json", []byte(`{"bomFormat":"CycloneDX"}`), imgs[0].Manifest)
	if err := c.PushReferrer(context.Background(), ref, sbom, imgs[0].Manifest); err != nil {
		t.Fatal(err)
	}
}

func TestPlatformMatch(t *testing.T) {
	for _, c := range []struct {
		index platform
		want  project.Target
		ok    bool
	}{
		{platform{"amd64", "linux", ""}, project.Target{OS: "linux", Arch: "amd64", Variant: "v3"}, true},
		{platform{"amd64", "linux", "v3"}, project.Target{OS: "linux", Arch: "amd64", Variant: "v3"}, true},
		{platform{"amd64", "linux", "v3"}, project.Target{OS: "linux", Arch: "amd64"}, false},
		{platform{"arm64", "linux", "v8"}, project.Target{OS: "linux", Arch: "arm64"}, true},
		{platform{"arm64", "linux", ""}, project.Target{OS: "linux", Arch: "arm64", Variant: "v8.2"}, true},
		{platform{"arm", "linux", "v6"}, project.Target{OS: "linux", Arch: "arm", Variant: "v7"}, false},
	} {
		if got := matches(c.index, c.want); got != c.ok {
			t.Errorf("matches(%+v, %s) = %v", c.index, c.want, got)
		}
	}
}

func TestPullChecksArchitecture(t *testing.T) {
	reg := newFakeRegistry(t)
	reg.anonymous = true
	ref, _ := ParseRef(strings.TrimPrefix(reg.srv.URL, "http://") + "/base")
	_, imgs := twoImages(t)
	c := NewClient(ref.Registry)
	c.Username, c.Password = "user", "secret"
	if err := c.Push(context.Background(), ref, imgs[0].Manifest, imgs[:1], nil); err != nil {
		t.Fatal(err)
	}
	ref.Digest = imgs[0].Manifest.Digest // a single-platform manifest: linux/amd64
	if _, err := NewClient(ref.Registry).Pull(context.Background(), ref, project.Target{OS: "linux", Arch: "arm64"}); err == nil || !strings.Contains(err.Error(), "amd64") {
		t.Errorf("pull of an amd64 base for arm64: %v", err)
	}
}

func TestCredentialsOnlyForPush(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DOCKER_CONFIG", "")
	t.Setenv("OCI_USERNAME", "user")
	t.Setenv("OCI_PASSWORD", "secret")
	if c := NewClient("gcr.io"); c.Username != "" {
		t.Errorf("a pull client got the push credentials: %q", c.Username)
	}
	if c := NewPushClient("ghcr.io"); c.Username != "user" {
		t.Errorf("push client: %q", c.Username)
	}
	// Wrong credentials for a public pull: the token is asked again
	// anonymously.
	reg := newFakeRegistry(t)
	reg.anonymous = true
	ref, _ := ParseRef(strings.TrimPrefix(reg.srv.URL, "http://") + "/base")
	_, imgs := twoImages(t)
	push := NewPushClient(ref.Registry)
	if err := push.Push(context.Background(), ref, imgs[0].Manifest, imgs[:1], []string{"v1"}); err != nil {
		t.Fatal(err)
	}
	pull := NewClient(ref.Registry)
	pull.Username, pull.Password = "wrong", "creds"
	ref.Tag = "v1"
	if _, err := pull.Pull(context.Background(), ref, project.Target{OS: "linux", Arch: "amd64"}); err != nil {
		t.Errorf("anonymous fallback: %v", err)
	}
}

func TestNewReferrer(t *testing.T) {
	_, imgs := twoImages(t)
	ref := NewReferrer("application/json", "application/vnd.cyclonedx+json", []byte(`{"bomFormat":"CycloneDX"}`), imgs[0].Manifest)
	var m struct {
		MediaType    string `json:"mediaType"`
		ArtifactType string `json:"artifactType"`
		Config       struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
			Size      int64  `json:"size"`
		} `json:"config"`
		Layers []struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
			Size      int64  `json:"size"`
		} `json:"layers"`
		Subject struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
			Size      int64  `json:"size"`
		} `json:"subject"`
	}
	if err := json.Unmarshal(ref.Manifest.Data, &m); err != nil {
		t.Fatal(err)
	}
	if ref.Manifest.MediaType != MediaTypeManifest || m.MediaType != MediaTypeManifest || m.ArtifactType != "application/json" || ref.ArtifactType != "application/json" {
		t.Errorf("types %+v", m)
	}
	if m.Config.MediaType != "application/vnd.oci.empty.v1+json" || m.Config.Size != 2 || m.Config.Digest != Digest([]byte("{}")) {
		t.Errorf("config %+v", m.Config)
	}
	if len(m.Layers) != 1 || m.Layers[0].MediaType != "application/vnd.cyclonedx+json" || m.Layers[0].Digest != Digest([]byte(`{"bomFormat":"CycloneDX"}`)) {
		t.Errorf("layers %+v", m.Layers)
	}
	if m.Subject.MediaType != MediaTypeManifest || m.Subject.Digest != imgs[0].Manifest.Digest || m.Subject.Size != int64(len(imgs[0].Manifest.Data)) {
		t.Errorf("subject %+v", m.Subject)
	}
	if len(ref.Blobs) != 2 {
		t.Errorf("blobs %d", len(ref.Blobs))
	}
}

func TestPushReferrer(t *testing.T) {
	for _, api := range []bool{true, false} {
		reg := newFakeRegistry(t)
		reg.referrers = api
		ref, err := ParseRef(strings.TrimPrefix(reg.srv.URL, "http://") + "/acme/shop")
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("OCI_USERNAME", "user")
		t.Setenv("OCI_PASSWORD", "secret")
		c := NewPushClient(ref.Registry)
		idx, imgs := twoImages(t)
		if err := c.Push(context.Background(), ref, idx, imgs, []string{"v1"}); err != nil {
			t.Fatal(err)
		}
		subject := imgs[0].Manifest
		sbom := NewReferrer("application/vnd.cyclonedx+json", "application/vnd.cyclonedx+json", []byte(`{"sbom":1}`), subject)
		for range 2 {
			if err := c.PushReferrer(context.Background(), ref, sbom, subject); err != nil {
				t.Fatalf("api %v: %v", api, err)
			}
		}
		if _, ok := reg.manifests[sbom.Manifest.Digest]; !ok {
			t.Errorf("api %v: referrer manifest not pushed", api)
		}
		if _, ok := reg.blobs[Digest([]byte(`{"sbom":1}`))]; !ok {
			t.Errorf("api %v: artifact not pushed", api)
		}
		tag := "sha256-" + strings.TrimPrefix(subject.Digest, "sha256:")
		got, ok := reg.manifests[tag]
		if api {
			if ok {
				t.Errorf("fallback tag written although the registry has the referrers API")
			}
			continue
		}
		if !ok || got[0] != MediaTypeIndex {
			t.Fatalf("no fallback index under %s: %v", tag, got)
		}
		var ix struct {
			Manifests []struct {
				MediaType    string `json:"mediaType"`
				Digest       string `json:"digest"`
				Size         int64  `json:"size"`
				ArtifactType string `json:"artifactType"`
			} `json:"manifests"`
		}
		if err := json.Unmarshal([]byte(got[1]), &ix); err != nil {
			t.Fatal(err)
		}
		if len(ix.Manifests) != 1 || ix.Manifests[0].Digest != sbom.Manifest.Digest || ix.Manifests[0].ArtifactType != "application/vnd.cyclonedx+json" ||
			ix.Manifests[0].MediaType != MediaTypeManifest || ix.Manifests[0].Size != int64(len(sbom.Manifest.Data)) {
			t.Errorf("fallback index %+v", ix.Manifests)
		}
		// Another referrer of the same subject joins the index.
		other := NewReferrer("application/spdx+json", "application/spdx+json", []byte(`{"spdx":1}`), subject)
		if err := c.PushReferrer(context.Background(), ref, other, subject); err != nil {
			t.Fatal(err)
		}
		json.Unmarshal([]byte(reg.manifests[tag][1]), &ix)
		if len(ix.Manifests) != 2 {
			t.Errorf("index after a second referrer %+v", ix.Manifests)
		}
	}
}

func TestReferrersAndIndex(t *testing.T) {
	for _, api := range []bool{true, false} {
		reg := newFakeRegistry(t)
		reg.referrers = api
		ref, _ := ParseRef(strings.TrimPrefix(reg.srv.URL, "http://") + "/acme/shop")
		t.Setenv("OCI_USERNAME", "user")
		t.Setenv("OCI_PASSWORD", "secret")
		c := NewPushClient(ref.Registry)
		idx, imgs := twoImages(t)
		if err := c.Push(context.Background(), ref, idx, imgs, []string{"v1"}); err != nil {
			t.Fatal(err)
		}
		sig := NewReferrer("application/vnd.tenon.signature.v1+json", "application/vnd.tenon.signature.v1+json", []byte(`{"sig":1}`), idx)
		sbom := NewReferrer("application/vnd.cyclonedx+json", "application/vnd.cyclonedx+json", []byte(`{"sbom":1}`), imgs[1].Manifest)
		for _, p := range []struct {
			r Referrer
			s Blob
		}{{sig, idx}, {sbom, imgs[1].Manifest}} {
			if err := c.PushReferrer(context.Background(), ref, p.r, p.s); err != nil {
				t.Fatal(err)
			}
		}
		tagged := ref
		tagged.Tag = "v1"
		gotIdx, manifests, err := c.Index(context.Background(), tagged)
		if err != nil || gotIdx.Digest != idx.Digest || len(manifests) != 2 || manifests[1].Digest != imgs[1].Manifest.Digest ||
			manifests[1].Platform == nil || *manifests[1].Platform != imgs[1].Platform {
			t.Fatalf("api %v: index %v %s %+v", api, err, gotIdx.Digest, manifests)
		}
		refs, err := c.Referrers(context.Background(), ref, idx.Digest)
		if err != nil || len(refs) != 1 || refs[0].Digest != sig.Manifest.Digest || refs[0].ArtifactType != "application/vnd.tenon.signature.v1+json" {
			t.Fatalf("api %v: referrers %v %+v", api, err, refs)
		}
		art, err := c.Artifact(context.Background(), ref, refs[0].Digest)
		if err != nil || string(art) != `{"sig":1}` {
			t.Errorf("api %v: artifact %v %s", api, err, art)
		}
		if refs, err := c.Referrers(context.Background(), ref, imgs[0].Manifest.Digest); err != nil || len(refs) != 0 {
			t.Errorf("api %v: no referrers %v %+v", api, err, refs)
		}
		reg.blobs[Digest([]byte(`{"sig":1}`))] = []byte("tampered")
		if _, err := c.Artifact(context.Background(), ref, refs[0].Digest); err == nil {
			t.Errorf("api %v: tampered artifact accepted", api)
		}
	}
}
