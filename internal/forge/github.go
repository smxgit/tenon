package forge

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// releases publishes through the releases API GitHub, Forgejo and Gitea
// share; they differ in authentication and in how assets are uploaded.
type releases struct {
	c      *client
	api    string
	repo   string
	github bool // else Forgejo or Gitea
}

type release struct {
	ID        int64   `json:"id"`
	UploadURL string  `json:"upload_url"`
	Assets    []asset `json:"assets"`
}

type asset struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	URL   string `json:"browser_download_url"`
	State string `json:"state"` // GitHub: "uploaded" once complete
}

func (h *releases) Publish(ctx context.Context, r Release) ([]string, error) {
	if h.github {
		h.c.extra.Set("Accept", "application/vnd.github+json")
		h.c.extra.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	rel, err := h.release(ctx, r)
	if err != nil {
		return nil, err
	}
	have := map[string]string{}
	for _, a := range rel.Assets {
		if h.github && a.State != "" && a.State != "uploaded" {
			// An interrupted upload: GitHub keeps the name until the
			// asset is deleted.
			u := h.api + "/repos/" + h.repo + "/releases/assets/" + strconv.FormatInt(a.ID, 10)
			if _, _, err := h.c.json(ctx, http.MethodDelete, u, nil, http.StatusNoContent, http.StatusNotFound); err != nil {
				return nil, err
			}
			continue
		}
		have[a.Name] = a.URL
	}
	var urls []string
	for _, f := range r.Files {
		name := filepath.Base(f)
		if u, ok := have[name]; ok {
			urls = append(urls, u)
			continue
		}
		a, err := h.upload(ctx, rel, f, name)
		if err != nil {
			return nil, err
		}
		if a.Name != name {
			return nil, renamed(name, a.Name)
		}
		urls = append(urls, a.URL)
	}
	return urls, nil
}

// release returns the release of the tag, creating it if needed.
func (h *releases) release(ctx context.Context, r Release) (*release, error) {
	base := h.api + "/repos/" + h.repo + "/releases"
	var rel release
	body, status, err := h.c.json(ctx, http.MethodGet, base+"/tags/"+url.PathEscape(r.Tag), nil, http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		in := map[string]any{"tag_name": r.Tag, "name": r.Name, "body": r.Notes, "prerelease": r.Prerelease}
		if body, _, err = h.c.json(ctx, http.MethodPost, base, in, http.StatusCreated); err != nil {
			return nil, err
		}
	}
	if err := json.Unmarshal(body, &rel); err != nil {
		return nil, fmt.Errorf("forge: release of %s: %w", r.Tag, err)
	}
	return &rel, nil
}

func (h *releases) upload(ctx context.Context, rel *release, path, name string) (*asset, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var (
		u      string
		body   io.Reader = f
		length           = st.Size()
		ctype            = "application/octet-stream"
	)
	if h.github {
		u, _, _ = strings.Cut(rel.UploadURL, "{")
		if u == "" {
			return nil, fmt.Errorf("forge: the release has no upload URL")
		}
	} else {
		u = h.api + "/repos/" + h.repo + "/releases/" + strconv.FormatInt(rel.ID, 10) + "/assets"
		// A multipart body of known length: the part header, the file,
		// the closing boundary.
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		if _, err := mw.CreateFormFile("attachment", name); err != nil {
			return nil, err
		}
		head := bytes.Clone(buf.Bytes())
		buf.Reset()
		mw.Close()
		tail := buf.Bytes()
		body = io.MultiReader(bytes.NewReader(head), f, bytes.NewReader(tail))
		length += int64(len(head) + len(tail))
		ctype = mw.FormDataContentType()
	}
	pu, err := url.Parse(u)
	if err != nil {
		return nil, err
	}
	q := pu.Query()
	q.Set("name", name)
	pu.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, pu.String(), body)
	if err != nil {
		return nil, err
	}
	req.ContentLength = length
	req.Header.Set("Content-Type", ctype)
	out, _, err := h.c.do(req, http.StatusCreated, http.StatusOK)
	if err != nil {
		return nil, fmt.Errorf("upload %s: %w", name, err)
	}
	var a asset
	if err := json.Unmarshal(out, &a); err != nil {
		return nil, fmt.Errorf("forge: upload %s: %w", name, err)
	}
	return &a, nil
}
