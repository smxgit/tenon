package oci

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/project"
)

func TestWriteLayout(t *testing.T) {
	amd, _ := Build(spec(), project.Target{OS: "linux", Arch: "amd64"})
	idx := Index([]Image{amd})
	dir := t.TempDir()
	if err := WriteLayout(dir, idx, []Image{amd}, "v1.2.0"); err != nil {
		t.Fatal(err)
	}
	for _, b := range []Blob{idx, amd.Manifest, amd.Config, amd.Layers[0]} {
		got, err := os.ReadFile(filepath.Join(dir, "blobs", "sha256", strings.TrimPrefix(b.Digest, "sha256:")))
		if err != nil || !bytes.Equal(got, b.Data) {
			t.Errorf("blob %s: %v", b.Digest, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "oci-layout")); string(b) != `{"imageLayoutVersion":"1.0.0"}` {
		t.Errorf("oci-layout %s", b)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "index.json"))
	if !strings.Contains(string(b), idx.Digest) || !strings.Contains(string(b), MediaTypeIndex) || !strings.Contains(string(b), "v1.2.0") {
		t.Errorf("index.json %s", b)
	}
}

func TestWriteDockerArchive(t *testing.T) {
	amd, _ := Build(spec(), project.Target{OS: "linux", Arch: "amd64"})
	var buf bytes.Buffer
	if err := WriteDockerArchive(&buf, amd, "ghcr.io/acme/shop:v1.2.0", created); err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(&buf)
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		files[h.Name], _ = io.ReadAll(tr)
	}
	var m []struct {
		Config           string
		RepoTags, Layers []string
	}
	if err := json.Unmarshal(files["manifest.json"], &m); err != nil {
		t.Fatalf("manifest.json %s: %v", files["manifest.json"], err)
	}
	cfgPath := "blobs/sha256/" + strings.TrimPrefix(amd.Config.Digest, "sha256:")
	if len(m) != 1 || m[0].Config != cfgPath || m[0].RepoTags[0] != "ghcr.io/acme/shop:v1.2.0" || len(m[0].Layers) != 1 {
		t.Errorf("manifest.json %s", files["manifest.json"])
	}
	for _, name := range []string{"oci-layout", "index.json", cfgPath, m[0].Layers[0]} {
		if _, ok := files[name]; !ok {
			t.Errorf("missing %s", name)
		}
	}
}

func TestCABundle(t *testing.T) {
	pem := []byte("-----BEGIN CERTIFICATE-----\nfake\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(pem) }))
	defer srv.Close()
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	oldURL, oldSum := caURL, caSum
	defer func() { caURL, caSum = oldURL, oldSum }()
	caURL, caSum = srv.URL+"/cacert-test.pem", Digest(pem)[len("sha256:"):]
	got, err := CABundle(context.Background(), "")
	if err != nil || !bytes.Equal(got, pem) {
		t.Fatalf("CABundle = %q, %v", got, err)
	}
	if got, err := CABundle(context.Background(), ""); err != nil || !bytes.Equal(got, pem) {
		t.Fatalf("cached: %q, %v", got, err)
	}
	caURL, caSum = srv.URL+"/cacert-other.pem", strings.Repeat("0", 64)
	if _, err := CABundle(context.Background(), ""); err == nil || !strings.Contains(err.Error(), strings.Repeat("0", 64)) {
		t.Errorf("wrong digest: %v", err)
	}
	if got, err := CABundle(context.Background(), "none"); err != nil || got != nil {
		t.Errorf("none: %q %v", got, err)
	}
	path := filepath.Join(t.TempDir(), "ca.pem")
	os.WriteFile(path, []byte("mine"), 0o644)
	if got, err := CABundle(context.Background(), path); err != nil || string(got) != "mine" {
		t.Errorf("path: %q %v", got, err)
	}
}
