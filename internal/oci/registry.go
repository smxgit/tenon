package oci

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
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

// NewClient returns a client for a registry host, with the credentials
// of the environment. Loopback registries are reached over plain HTTP,
// every other one over HTTPS.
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
	if c.Username != "" {
		req.SetBasicAuth(c.Username, c.Password)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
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
	resp, err := c.do(ctx, http.MethodPut, c.url(r, "manifests", ref), http.Header{"Content-Type": {b.MediaType}}, b.Data)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		return failed(resp, "manifest "+ref)
	}
	return nil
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
		want := platformOf(t)
		var found *descriptor
		for i, d := range idx.Manifests {
			if d.Platform != nil && d.Platform.OS == want.OS && d.Platform.Architecture == want.Architecture &&
				(d.Platform.Variant == want.Variant || want.Variant == "" && d.Platform.Variant == "v8") {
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
