package forge

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

// gitlab uploads the assets to the project's generic package registry
// and links them from a release.
type gitlab struct {
	c       *client
	api     string
	project string
	name    string // the generic package
}

type link struct {
	Name     string `json:"name"`
	URL      string `json:"url"`
	LinkType string `json:"link_type"`
}

func (g *gitlab) Publish(ctx context.Context, r Release) ([]string, error) {
	base := g.api + "/projects/" + url.PathEscape(g.project)
	pkg := base + "/packages/generic/" + url.PathEscape(g.name) + "/" + url.PathEscape(r.Tag) + "/"
	relURL := base + "/releases/" + url.PathEscape(r.Tag)
	body, status, err := g.c.json(ctx, http.MethodGet, relURL, nil, http.StatusOK, http.StatusNotFound)
	if err != nil {
		return nil, err
	}
	exists := status == http.StatusOK
	have := map[string]bool{}
	if exists {
		var rel struct {
			Assets struct {
				Links []link `json:"links"`
			} `json:"assets"`
		}
		if err := json.Unmarshal(body, &rel); err != nil {
			return nil, fmt.Errorf("forge: release of %s: %w", r.Tag, err)
		}
		for _, l := range rel.Assets.Links {
			have[l.Name] = true
		}
	}
	var urls []string
	var added []link
	for _, f := range r.Files {
		name := filepath.Base(f)
		u := pkg + url.PathEscape(name)
		urls = append(urls, u)
		if have[name] {
			continue
		}
		if err := g.upload(ctx, f, u); err != nil {
			return nil, fmt.Errorf("upload %s: %w", name, err)
		}
		added = append(added, link{Name: name, URL: u, LinkType: "package"})
	}
	if !exists {
		in := map[string]any{"tag_name": r.Tag, "name": r.Name, "description": r.Notes, "assets": map[string]any{"links": added}}
		if _, _, err := g.c.json(ctx, http.MethodPost, base+"/releases", in, http.StatusCreated); err != nil {
			return nil, err
		}
		return urls, nil
	}
	for _, l := range added {
		if _, _, err := g.c.json(ctx, http.MethodPost, relURL+"/assets/links", l, http.StatusCreated); err != nil {
			return nil, err
		}
	}
	return urls, nil
}

func (g *gitlab) upload(ctx context.Context, path, u string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u, f)
	if err != nil {
		return err
	}
	req.ContentLength = st.Size()
	req.Header.Set("Content-Type", "application/octet-stream")
	_, _, err = g.c.do(req, http.StatusCreated, http.StatusOK)
	return err
}
