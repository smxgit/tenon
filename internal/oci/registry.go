package oci

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/smxgit/tenon/internal/project"
)

// Media types of Docker's manifests, read when pulling a base image.
const (
	dockerList         = "application/vnd.docker.distribution.manifest.list.v2+json"
	dockerManifestType = "application/vnd.docker.distribution.manifest.v2+json"
	dockerLayer        = "application/vnd.docker.image.rootfs.diff.tar.gzip"
)

// maxBlob bounds what Pull reads into memory.
const maxBlob = 1 << 30

// Client talks to one registry through the OCI Distribution API.
type Client struct {
	HTTP               *http.Client
	Username, Password string
	base               string
	token              string
}

// NewPushClient returns a client for the registry images are pushed to:
// OCI_USERNAME and OCI_PASSWORD when set, else as NewClient.
func NewPushClient(registry string) *Client {
	c := NewClient(registry)
	if u := os.Getenv("OCI_USERNAME"); u != "" {
		c.Username, c.Password = u, os.Getenv("OCI_PASSWORD")
	}
	return c
}

// NewClient returns a client for a registry host, with its credentials
// from the docker configuration, if any: the push credentials of the
// environment never go to another registry. Loopback registries are
// reached over plain HTTP, every other one over HTTPS.
func NewClient(registry string) *Client {
	c := &Client{HTTP: http.DefaultClient, base: "https://" + registry}
	host, _, err := net.SplitHostPort(registry)
	if err != nil {
		host = registry
	}
	if host == "localhost" || net.ParseIP(strings.Trim(host, "[]")).IsLoopback() {
		c.base = "http://" + registry
	}
	c.Username, c.Password = credentials(registry)
	return c
}

// do sends a request, authenticating once if the registry asks.
func (c *Client) do(ctx context.Context, method, target string, header http.Header, body []byte) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		for k, v := range header {
			req.Header[k] = v
		}
		if c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		} else if c.Username != "" && strings.HasPrefix(c.base, "https://") || c.Username != "" && attempt > 0 {
			req.SetBasicAuth(c.Username, c.Password)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusUnauthorized || attempt > 0 {
			return resp, nil
		}
		challenge := resp.Header.Get("WWW-Authenticate")
		resp.Body.Close()
		if err := c.authenticate(ctx, challenge); err != nil {
			return nil, err
		}
	}
}

// authenticate answers a challenge: basic credentials, or a token from
// the realm of a bearer challenge.
func (c *Client) authenticate(ctx context.Context, challenge string) error {
	scheme, params, err := parseChallenge(challenge)
	if err != nil {
		return fmt.Errorf("registry %s: %w", c.base, err)
	}
	if scheme == "basic" {
		if c.Username == "" {
			return fmt.Errorf("registry %s wants credentials: set OCI_USERNAME and OCI_PASSWORD", c.base)
		}
		c.token = ""
		return nil
	}
	if scheme != "bearer" || params["realm"] == "" {
		return fmt.Errorf("registry %s: unsupported authentication %q", c.base, challenge)
	}
	u, err := url.Parse(params["realm"])
	if err != nil {
		return err
	}
	q := u.Query()
	for _, k := range []string{"service", "scope"} {
		if params[k] != "" {
			q.Set(k, params[k])
		}
	}
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	if u.Scheme != "https" && !strings.HasPrefix(c.base, "http://") {
		return fmt.Errorf("registry %s: token realm %s is not HTTPS", c.base, params["realm"])
	}
	if c.Username != "" {
		req.SetBasicAuth(c.Username, c.Password)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized && c.Username != "" {
		// Credentials meant for something else: public images are read
		// anonymously.
		resp.Body.Close()
		anon, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return err
		}
		if resp, err = c.HTTP.Do(anon); err != nil {
			return err
		}
		defer resp.Body.Close()
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("registry token from %s: %s (check OCI_USERNAME and OCI_PASSWORD)", u.Host, resp.Status)
	}
	var tok struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, &tok, json.RejectUnknownMembers(false)); err != nil {
		return fmt.Errorf("registry token: %w", err)
	}
	if c.token = tok.Token; c.token == "" {
		c.token = tok.AccessToken
	}
	if c.token == "" {
		return fmt.Errorf("registry token from %s: empty", u.Host)
	}
	return nil
}

func (c *Client) url(r Ref, kind, ref string) string {
	return c.base + "/v2/" + r.Repository + "/" + kind + "/" + ref
}

func failed(resp *http.Response, what string) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	return fmt.Errorf("%s: %s %s", what, resp.Status, strings.TrimSpace(string(b)))
}

// pushBlob uploads a blob unless the repository has it.
func (c *Client) pushBlob(ctx context.Context, r Ref, b Blob) error {
	resp, err := c.do(ctx, http.MethodHead, c.url(r, "blobs", b.Digest), nil, nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	resp, err = c.do(ctx, http.MethodPost, c.base+"/v2/"+r.Repository+"/blobs/uploads/", nil, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		return failed(resp, "start upload of "+b.Digest)
	}
	loc, err := resp.Location()
	if err != nil {
		return fmt.Errorf("upload of %s: %w", b.Digest, err)
	}
	q := loc.Query()
	q.Set("digest", b.Digest)
	loc.RawQuery = q.Encode()
	put, err := c.do(ctx, http.MethodPut, loc.String(), http.Header{"Content-Type": {"application/octet-stream"}}, b.Data)
	if err != nil {
		return err
	}
	defer put.Body.Close()
	if put.StatusCode != http.StatusCreated {
		return failed(put, "upload of "+b.Digest)
	}
	return nil
}

func (c *Client) putManifest(ctx context.Context, r Ref, ref string, b Blob) error {
	_, err := c.putManifestHeader(ctx, r, ref, b)
	return err
}

// putManifestHeader puts a manifest and returns the response's header.
func (c *Client) putManifestHeader(ctx context.Context, r Ref, ref string, b Blob) (http.Header, error) {
	resp, err := c.do(ctx, http.MethodPut, c.url(r, "manifests", ref), http.Header{"Content-Type": {b.MediaType}}, b.Data)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return nil, failed(resp, "manifest "+ref)
	}
	return resp.Header, nil
}

// PushReferrer uploads a referrer of subject. A registry with the
// referrers API answers with OCI-Subject; for another, the referrer is
// added to the index under the tag sha256-<hex of subject>, as OCI 1.1
// describes the fallback.
func (c *Client) PushReferrer(ctx context.Context, r Ref, ref Referrer, subject Blob) error {
	for _, b := range ref.Blobs {
		if err := c.pushBlob(ctx, r, b); err != nil {
			return err
		}
	}
	h, err := c.putManifestHeader(ctx, r, ref.Manifest.Digest, ref.Manifest)
	if err != nil {
		return err
	}
	if h.Get("OCI-Subject") != "" {
		return nil
	}
	tag := strings.Replace(subject.Digest, ":", "-", 1)
	idx := index{SchemaVersion: 2, MediaType: MediaTypeIndex, Manifests: []descriptor{}}
	resp, err := c.do(ctx, http.MethodGet, c.url(r, "manifests", tag), http.Header{"Accept": {MediaTypeIndex}}, nil)
	if err != nil {
		return err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxBlob))
		resp.Body.Close()
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, &idx); err != nil {
			return fmt.Errorf("referrers of %s: %w", subject.Digest, err)
		}
	case http.StatusNotFound:
		resp.Body.Close()
	default:
		defer resp.Body.Close()
		return failed(resp, "referrers of "+subject.Digest)
	}
	for _, d := range idx.Manifests {
		if d.Digest == ref.Manifest.Digest {
			return nil
		}
	}
	d := ref.Manifest.descriptor()
	d.ArtifactType = ref.ArtifactType
	idx.Manifests = append(idx.Manifests, d)
	return c.putManifest(ctx, r, tag, NewBlob(MediaTypeIndex, marshal(idx)))
}

// Push uploads the images, their manifests, and the index under each tag.
func (c *Client) Push(ctx context.Context, r Ref, idx Blob, images []Image, tags []string) error {
	seen := map[string]bool{}
	for _, img := range images {
		for _, b := range append([]Blob{img.Config}, img.Layers...) {
			if !seen[b.Digest] {
				seen[b.Digest] = true
				if err := c.pushBlob(ctx, r, b); err != nil {
					return err
				}
			}
		}
		if err := c.putManifest(ctx, r, img.Manifest.Digest, img.Manifest); err != nil {
			return err
		}
	}
	for _, tag := range tags {
		if err := c.putManifest(ctx, r, tag, idx); err != nil {
			return err
		}
	}
	return nil
}

// fetch gets a blob or manifest and checks its digest when it is known.
func (c *Client) fetch(ctx context.Context, target string, accept []string, digest string) (string, []byte, error) {
	resp, err := c.do(ctx, http.MethodGet, target, http.Header{"Accept": {strings.Join(accept, ", ")}}, nil)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, failed(resp, target)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBlob))
	if err != nil {
		return "", nil, err
	}
	if digest != "" && Digest(b) != digest {
		return "", nil, fmt.Errorf("%s: digest %s, want %s", target, Digest(b), digest)
	}
	mt, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	return mt, b, nil
}

// Pull gets the image of a platform: through the index when the
// reference names one, with every digest checked.
func (c *Client) Pull(ctx context.Context, r Ref, t project.Target) (*Image, error) {
	ref := r.Digest
	if ref == "" {
		ref = r.Tag
	}
	if ref == "" {
		ref = "latest"
	}
	accept := []string{MediaTypeIndex, MediaTypeManifest, dockerList, dockerManifestType}
	mt, body, err := c.fetch(ctx, c.url(r, "manifests", ref), accept, r.Digest)
	if err != nil {
		return nil, err
	}
	if mt == MediaTypeIndex || mt == dockerList {
		var idx index
		if err := json.Unmarshal(body, &idx, json.RejectUnknownMembers(false)); err != nil {
			return nil, fmt.Errorf("index of %s: %w", r, err)
		}
		var found *descriptor
		for i, d := range idx.Manifests {
			if d.Platform != nil && matches(*d.Platform, t) {
				found = &idx.Manifests[i]
				break
			}
		}
		if found == nil {
			return nil, fmt.Errorf("%s has no image for %s", r, t)
		}
		if mt, body, err = c.fetch(ctx, c.url(r, "manifests", found.Digest), accept, found.Digest); err != nil {
			return nil, err
		}
	}
	var m manifest
	if err := json.Unmarshal(body, &m, json.RejectUnknownMembers(false)); err != nil {
		return nil, fmt.Errorf("manifest of %s: %w", r, err)
	}
	img := &Image{Platform: t}
	_, cfg, err := c.fetch(ctx, c.url(r, "blobs", m.Config.Digest), nil, m.Config.Digest)
	if err != nil {
		return nil, err
	}
	img.Config = NewBlob(MediaTypeConfig, cfg)
	var arch platform
	if err := json.Unmarshal(cfg, &arch, json.RejectUnknownMembers(false)); err != nil {
		return nil, fmt.Errorf("config of %s: %w", r, err)
	}
	if !matches(arch, t) {
		v := arch.OS + "/" + arch.Architecture
		if arch.Variant != "" {
			v += "/" + arch.Variant
		}
		return nil, fmt.Errorf("%s is an image for %s, not %s", r, v, t)
	}
	for _, l := range m.Layers {
		if l.MediaType != MediaTypeLayerGzip && l.MediaType != dockerLayer {
			return nil, fmt.Errorf("%s: layer type %s is not supported", r, l.MediaType)
		}
		_, b, err := c.fetch(ctx, c.url(r, "blobs", l.Digest), nil, l.Digest)
		if err != nil {
			return nil, err
		}
		img.Layers = append(img.Layers, NewBlob(MediaTypeLayerGzip, b))
	}
	img.Manifest = NewBlob(MediaTypeManifest, body)
	if mt == dockerManifestType {
		img.Manifest.MediaType = dockerManifestType
	}
	return img, nil
}

// matches reports whether an image of platform p runs on target t. An
// amd64 image without a level runs on every level; arm64 images say v8 or
// nothing for the same thing.
func matches(p platform, t project.Target) bool {
	want := platformOf(t)
	if p.OS != want.OS || p.Architecture != want.Architecture {
		return false
	}
	switch {
	case p.Variant == want.Variant:
		return true
	case want.Architecture == "amd64":
		return p.Variant == ""
	case want.Architecture == "arm64":
		return (p.Variant == "" || p.Variant == "v8") && (want.Variant == "" || want.Variant == "v8")
	}
	return false
}

// Descriptor points at a manifest: one of an index, or a referrer.
type Descriptor struct {
	MediaType, Digest, ArtifactType string
	Size                            int64
	// Platform is the platform of an index entry; nil for a referrer.
	Platform *project.Target
}

func publicDescriptor(d descriptor) Descriptor {
	out := Descriptor{MediaType: d.MediaType, Digest: d.Digest, ArtifactType: d.ArtifactType, Size: d.Size}
	if p := d.Platform; p != nil {
		out.Platform = &project.Target{OS: p.OS, Arch: p.Architecture, Variant: p.Variant}
	}
	return out
}

// Index gets the image index r names (by tag or digest) and its entries.
func (c *Client) Index(ctx context.Context, r Ref) (Blob, []Descriptor, error) {
	ref := cmp.Or(r.Digest, r.Tag, "latest")
	mt, body, err := c.fetch(ctx, c.url(r, "manifests", ref), []string{MediaTypeIndex}, r.Digest)
	if err != nil {
		return Blob{}, nil, err
	}
	if mt != MediaTypeIndex {
		return Blob{}, nil, fmt.Errorf("%s is a %s, not an image index", r, mt)
	}
	var idx index
	if err := json.Unmarshal(body, &idx, json.RejectUnknownMembers(false)); err != nil {
		return Blob{}, nil, fmt.Errorf("index of %s: %w", r, err)
	}
	var out []Descriptor
	for _, d := range idx.Manifests {
		out = append(out, publicDescriptor(d))
	}
	return NewBlob(MediaTypeIndex, body), out, nil
}

// Referrers lists the referrers of the manifest subject: through the
// referrers API, else the sha256-<hex> tag index.
func (c *Client) Referrers(ctx context.Context, r Ref, subject string) ([]Descriptor, error) {
	read := func(target string) ([]Descriptor, bool, error) {
		resp, err := c.do(ctx, http.MethodGet, target, http.Header{"Accept": {MediaTypeIndex}}, nil)
		if err != nil {
			return nil, false, err
		}
		defer resp.Body.Close()
		if resp.StatusCode == http.StatusNotFound {
			return nil, false, nil
		}
		if resp.StatusCode != http.StatusOK {
			return nil, false, failed(resp, "referrers of "+subject)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxBlob))
		if err != nil {
			return nil, false, err
		}
		var idx index
		if err := json.Unmarshal(b, &idx, json.RejectUnknownMembers(false)); err != nil {
			return nil, false, fmt.Errorf("referrers of %s: %w", subject, err)
		}
		var out []Descriptor
		for _, d := range idx.Manifests {
			out = append(out, publicDescriptor(d))
		}
		return out, true, nil
	}
	out, ok, err := read(c.base + "/v2/" + r.Repository + "/referrers/" + subject)
	if err != nil || ok {
		return out, err
	}
	out, _, err = read(c.url(r, "manifests", strings.Replace(subject, ":", "-", 1)))
	return out, err
}

// Artifact returns the artifact of the referrer manifest at digest: its
// first layer, both digests checked.
func (c *Client) Artifact(ctx context.Context, r Ref, digest string) ([]byte, error) {
	_, body, err := c.fetch(ctx, c.url(r, "manifests", digest), []string{MediaTypeManifest}, digest)
	if err != nil {
		return nil, err
	}
	var m manifest
	if err := json.Unmarshal(body, &m, json.RejectUnknownMembers(false)); err != nil {
		return nil, fmt.Errorf("referrer %s: %w", digest, err)
	}
	if len(m.Layers) == 0 {
		return nil, fmt.Errorf("referrer %s has no artifact", digest)
	}
	_, b, err := c.fetch(ctx, c.url(r, "blobs", m.Layers[0].Digest), nil, m.Layers[0].Digest)
	return b, err
}
