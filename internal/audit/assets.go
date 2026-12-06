package audit

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"

	"github.com/smxgit/tenon/internal/yaml"
)

// Asset is an entry of assets.lock: a front-end file embedded in a module.
type Asset struct {
	Name, Ecosystem, Version string
	// File is the file's slash path, relative to the module that embeds it.
	File string
	// SHA256 is the hex digest of the file and License its SPDX
	// identifier, as assets.lock records them; empty when it does not.
	SHA256, License string
}

// ReadAssetsLock reads the entries of an assets.lock file.
func ReadAssetsLock(b []byte) ([]Asset, error) {
	root, err := yaml.Parse(b)
	if err != nil {
		return nil, fmt.Errorf("assets.lock: %w", err)
	}
	var list *yaml.Node
	for _, p := range root.Pairs {
		if p.Key == "assets" {
			list = p.Value
		}
	}
	if list == nil || list.Kind != yaml.Sequence {
		return nil, errors.New("assets.lock: want a list under assets")
	}
	var out []Asset
	for _, it := range list.Items {
		if it.Kind != yaml.Mapping {
			return nil, fmt.Errorf("assets.lock:%d: want an entry with name, ecosystem and version", it.Line)
		}
		f := map[string]string{}
		for _, p := range it.Pairs {
			if p.Value.Kind == yaml.Scalar {
				f[p.Key] = p.Value.Value
			}
		}
		a := Asset{Name: f["name"], Ecosystem: f["ecosystem"], Version: f["version"], File: f["file"],
			SHA256: f["sha256"], License: f["license"]}
		if a.Name == "" || a.Ecosystem == "" || a.Version == "" {
			return nil, fmt.Errorf("assets.lock:%d: an entry needs name, ecosystem and version", it.Line)
		}
		out = append(out, a)
	}
	return out, nil
}

const tenonModule = "github.com/smxgit/tenon"

// LockedAssets returns the assets of the application's assets.lock, if
// any, and of the Tenon module it requires. Files of the Tenon module are
// prefixed with its path.
func LockedAssets(ctx context.Context, dir string) ([]Asset, error) {
	out, err := readLock(filepath.Join(dir, "assets.lock"), "")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "go", "list", "-m", "-e", "-json", tenonModule)
	cmd.Dir = dir
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list -m %s: %w", tenonModule, err)
	}
	var m struct {
		Dir     string
		Main    bool
		Error   *struct{ Err string }
		Replace *struct{ Dir string }
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("go list -m %s: %w", tenonModule, err)
	}
	if m.Main || m.Error != nil {
		return out, nil // Tenon itself, read above; or not required
	}
	mdir := m.Dir
	if m.Replace != nil && m.Replace.Dir != "" {
		mdir = m.Replace.Dir
		if !filepath.IsAbs(mdir) {
			mdir = filepath.Join(dir, mdir)
		}
	}
	if mdir == "" {
		return out, nil // not downloaded: go mod download, or the build, fetches it
	}
	tenon, err := readLock(filepath.Join(mdir, "assets.lock"), tenonModule)
	return append(out, tenon...), err
}

func readLock(file, prefix string) ([]Asset, error) {
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	as, err := ReadAssetsLock(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if prefix != "" {
		for i := range as {
			as[i].File = path.Join(prefix, as[i].File)
		}
	}
	return as, nil
}

// OSV is the default OSV endpoint.
const OSV = "https://api.osv.dev"

// Assets queries OSV (endpoint + /v1/querybatch) for the assets: every
// known vulnerability is a blocking finding.
func Assets(ctx context.Context, client *http.Client, endpoint string, assets []Asset) ([]Finding, error) {
	if len(assets) == 0 {
		return nil, nil
	}
	type query struct {
		Package struct {
			Name      string `json:"name"`
			Ecosystem string `json:"ecosystem"`
		} `json:"package"`
		Version string `json:"version"`
	}
	var req struct {
		Queries []query `json:"queries"`
	}
	for _, a := range assets {
		var q query
		q.Package.Name, q.Package.Ecosystem, q.Version = a.Name, a.Ecosystem, a.Version
		req.Queries = append(req.Queries, q)
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v1/querybatch", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(r)
	if err != nil {
		return nil, fmt.Errorf("OSV: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("OSV: %s", resp.Status)
	}
	var res struct {
		Results []struct {
			Vulns []struct {
				ID string `json:"id"`
			} `json:"vulns"`
		} `json:"results"`
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("OSV: %w", err)
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return nil, fmt.Errorf("OSV: %w", err)
	}
	var out []Finding
	for i, r := range res.Results {
		if i >= len(assets) {
			break
		}
		a := assets[i]
		for _, v := range r.Vulns {
			out = append(out, Finding{Check: "assets", Rule: v.ID, File: a.File, Blocking: true,
				Message: fmt.Sprintf("%s %s (%s): %s, https://osv.dev/vulnerability/%s", a.Name, a.Version, a.Ecosystem, v.ID, v.ID)})
		}
	}
	return out, nil
}
