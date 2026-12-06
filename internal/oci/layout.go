package oci

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/release"
)

const refName = "org.opencontainers.image.ref.name"

// blobPath is where a layout keeps a blob.
func blobPath(digest string) string {
	return path.Join("blobs", "sha256", strings.TrimPrefix(digest, "sha256:"))
}

// WriteLayout writes an OCI image layout to dir: the index, the images,
// and index.json naming the index ref.
func WriteLayout(dir string, idx Blob, images []Image, ref string) error {
	files := map[string][]byte{
		"oci-layout": []byte(`{"imageLayoutVersion":"1.0.0"}`),
	}
	top := idx.descriptor()
	top.Annotations = map[string]string{refName: ref}
	files["index.json"] = marshal(index{SchemaVersion: 2, MediaType: MediaTypeIndex, Manifests: []descriptor{top}})
	for _, b := range append([]Blob{idx}, blobsOf(images)...) {
		files[blobPath(b.Digest)] = b.Data
	}
	for name, data := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func blobsOf(images []Image) []Blob {
	var out []Blob
	for _, img := range images {
		out = append(out, img.Manifest, img.Config)
		out = append(out, img.Layers...)
	}
	return out
}

// dockerManifest is an entry of the manifest.json that docker load reads.
type dockerManifest struct {
	Config   string   `json:"Config"`
	RepoTags []string `json:"RepoTags"`
	Layers   []string `json:"Layers"`
}

// WriteDockerArchive writes the image of one platform as a tar that both
// docker load and podman load read: an OCI layout plus manifest.json.
func WriteDockerArchive(w io.Writer, img Image, repoTag string, mtime time.Time) error {
	top := img.Manifest.descriptor()
	p := platformOf(img.Platform)
	top.Platform = &p
	top.Annotations = map[string]string{refName: repoTag[strings.LastIndexByte(repoTag, ':')+1:], "io.containerd.image.name": repoTag}
	dm := dockerManifest{Config: blobPath(img.Config.Digest), RepoTags: []string{repoTag}}
	for _, l := range img.Layers {
		dm.Layers = append(dm.Layers, blobPath(l.Digest))
	}
	files := []release.File{
		{Name: "blobs", Mode: fs.ModeDir | 0o755},
		{Name: "blobs/sha256", Mode: fs.ModeDir | 0o755},
		{Name: "oci-layout", Mode: 0o644, Data: []byte(`{"imageLayoutVersion":"1.0.0"}`)},
		{Name: "index.json", Mode: 0o644, Data: marshal(index{SchemaVersion: 2, MediaType: MediaTypeIndex, Manifests: []descriptor{top}})},
		{Name: "manifest.json", Mode: 0o644, Data: marshal([]dockerManifest{dm})},
	}
	for _, b := range blobsOf([]Image{img}) {
		files = append(files, release.File{Name: blobPath(b.Digest), Mode: 0o644, Data: b.Data})
	}
	return release.WriteTar(w, files, mtime)
}

// The CA bundle of scratch images: Mozilla's, as curl publishes it,
// pinned by date and digest. Variables so that tests can serve their own.
var (
	caURL = "https://curl.se/ca/cacert-2026-12-03.pem"
	caSum = "e356a5219f234da64b8589947e3a6f1ed9fc0906358c8d354d804bf3c0ff2f12"
)

// CABundle returns the CA bundle of image.ca-certificates: "" for the
// pinned Mozilla bundle (downloaded once, then read from the user cache
// directory, checked against its digest), "none" for no bundle, or a
// file.
func CABundle(ctx context.Context, setting string) ([]byte, error) {
	switch setting {
	case "none":
		return nil, nil
	case "":
	default:
		return os.ReadFile(setting)
	}
	want := "sha256:" + caSum
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	file := filepath.Join(cache, "tenon", path.Base(caURL))
	if b, err := os.ReadFile(file); err == nil && Digest(b) == want {
		return b, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, caURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("CA bundle: %w (or set image.ca-certificates to a file)", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CA bundle: %s: %s", caURL, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if got := Digest(b); got != want {
		return nil, fmt.Errorf("CA bundle %s: digest %s, want %s", caURL, got, want)
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err == nil {
		tmp := file + ".tmp"
		if os.WriteFile(tmp, b, 0o644) == nil {
			_ = os.Rename(tmp, file)
		}
	}
	return bytes.Clone(b), nil
}
