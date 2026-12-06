// Package forge publishes a release on the forge a pipeline runs on:
// GitHub Releases, GitLab generic packages and releases, Forgejo and
// Gitea releases.
package forge

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/smxgit/tenon/internal/ci"
)

// Release is a release to publish for a tag.
type Release struct {
	Tag, Name, Notes string
	// Files are the paths of the assets; each is published under its base
	// name.
	Files      []string
	Prerelease bool
}

// Publisher publishes a release. Publishing again for the same tag adds
// only the missing assets.
type Publisher interface {
	// Publish creates the release if it does not exist, uploads the
	// files it lacks, and returns the download URL of every file.
	Publish(ctx context.Context, r Release) ([]string, error)
}

// For returns the publisher of the forge e runs on, for the project
// name. It returns nil and no error when the forge is unknown or the
// pipeline gave no token: the release then stays in dist/.
func For(e ci.Env, name string, client *http.Client) (Publisher, error) {
	if e.Token == "" {
		return nil, nil
	}
	if client == nil {
		client = http.DefaultClient
	}
	api, err := url.Parse(strings.TrimSuffix(e.APIURL, "/"))
	switch e.Platform {
	case "github", "forgejo", "gitlab":
		if err != nil || api.Host == "" || (api.Scheme != "https" && api.Scheme != "http") {
			return nil, fmt.Errorf("forge: %s API URL %q is not valid", e.Platform, e.APIURL)
		}
	default:
		return nil, nil
	}
	hosts := []string{api.Host}
	switch e.Platform {
	case "github":
		if api.Host == "api.github.com" {
			hosts = append(hosts, "uploads.github.com")
		}
		if e.Repository == "" {
			return nil, fmt.Errorf("forge: no repository given")
		}
		return &releases{c: newClient(client, "Authorization", "Bearer "+e.Token, hosts), api: api.String(), repo: e.Repository, github: true}, nil
	case "forgejo":
		if e.Repository == "" {
			return nil, fmt.Errorf("forge: no repository given")
		}
		return &releases{c: newClient(client, "Authorization", "token "+e.Token, hosts), api: api.String(), repo: e.Repository}, nil
	default:
		if e.ProjectID == "" {
			return nil, fmt.Errorf("forge: no GitLab project ID given")
		}
		return &gitlab{c: newClient(client, "JOB-TOKEN", e.Token, hosts), api: api.String(), project: e.ProjectID, name: name}, nil
	}
}

// client sends requests with the token, only to the forge's hosts.
type client struct {
	http          *http.Client
	header, value string
	hosts         []string
	extra         http.Header
}

func newClient(h *http.Client, header, value string, hosts []string) *client {
	c := &client{header: header, value: value, hosts: hosts, extra: http.Header{}}
	hc := *h
	// A redirect would carry the token header to wherever it points.
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if !slices.Contains(c.hosts, req.URL.Host) {
			return fmt.Errorf("forge: refusing a redirect to %s", req.URL.Host)
		}
		if len(via) >= 10 {
			return fmt.Errorf("forge: too many redirects")
		}
		return nil
	}
	c.http = &hc
	return c
}

// do sends req and returns its body when its status is one of want.
func (c *client) do(req *http.Request, want ...int) ([]byte, int, error) {
	if !slices.Contains(c.hosts, req.URL.Host) {
		return nil, 0, fmt.Errorf("forge: refusing to send the token to host %s", req.URL.Host)
	}
	req.Header.Set(c.header, c.value)
	for k, v := range c.extra {
		req.Header[k] = v
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if !slices.Contains(want, resp.StatusCode) {
		return body, resp.StatusCode, fmt.Errorf("forge: %s %s: %s: %s", req.Method, req.URL.Path, resp.Status, snippet(body))
	}
	return body, resp.StatusCode, nil
}

// json sends v as a JSON body.
func (c *client) json(ctx context.Context, method, u string, v any, want ...int) ([]byte, int, error) {
	var body io.Reader
	if v != nil {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, 0, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, 0, err
	}
	if v != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return c.do(req, want...)
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}

// renamed reports an asset the forge stored under another name.
func renamed(want, got string) error {
	return fmt.Errorf("forge: %s was stored as %s: the forge rewrites the name, so the links in SHA256SUMS and the manifests would break", want, got)
}
