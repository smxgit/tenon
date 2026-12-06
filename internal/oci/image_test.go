package oci

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json/v2"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/project"
)

var created = time.Unix(1_700_000_000, 0).UTC()

func spec() Spec {
	return Spec{Name: "shop", Version: "v1.2.0", Revision: "abc123", Source: "https://example.com/shop",
		Created: created, Binary: []byte("ELF binary"), CABundle: []byte("-----BEGIN CERTIFICATE-----\n")}
}

var armv7 = project.Target{OS: "linux", Arch: "arm", Variant: "v7"}

type entry struct {
	mode     int64
	uid, gid int
	data     string
}

func layerEntries(t *testing.T, b Blob) map[string]entry {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(b.Data))
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]entry{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		out[h.Name] = entry{h.Mode, h.Uid, h.Gid, string(data)}
	}
}

func TestBuildScratch(t *testing.T) {
	img, err := Build(spec(), armv7)
	if err != nil {
		t.Fatal(err)
	}
	if len(img.Layers) != 1 || img.Layers[0].MediaType != MediaTypeLayerGzip {
		t.Fatalf("layers %+v", img.Layers)
	}
	e := layerEntries(t, img.Layers[0])
	checks := map[string]entry{
		"app/shop":                          {0o755, 0, 0, "ELF binary"},
		"etc/ssl/certs/ca-certificates.crt": {0o644, 0, 0, "-----BEGIN CERTIFICATE-----\n"},
		"etc/passwd":                        {0o644, 0, 0, "root:x:0:0:root:/root:/sbin/nologin\nnonroot:x:65532:65532:nonroot:/data:/sbin/nologin\n"},
		"etc/group":                         {0o644, 0, 0, "root:x:0:\nnonroot:x:65532:\n"},
		"tmp/":                              {0o1777, 0, 0, ""},
		"data/":                             {0o755, 65532, 65532, ""},
	}
	for name, want := range checks {
		if got, ok := e[name]; !ok || got != want {
			t.Errorf("%s = %+v (present %v), want %+v", name, got, ok, want)
		}
	}
	var cfg struct {
		Created      time.Time `json:"created"`
		OS           string    `json:"os"`
		Architecture string    `json:"architecture"`
		Variant      string    `json:"variant"`
		Config       struct {
			User         string
			Entrypoint   []string
			Env          []string
			WorkingDir   string
			ExposedPorts map[string]struct{}
			Labels       map[string]string
		} `json:"config"`
		RootFS struct {
			Type    string   `json:"type"`
			DiffIDs []string `json:"diff_ids"`
		} `json:"rootfs"`
	}
	if err := json.Unmarshal(img.Config.Data, &cfg); err != nil {
		t.Fatal(err)
	}
	c := cfg.Config
	if cfg.OS != "linux" || cfg.Architecture != "arm" || cfg.Variant != "v7" || !cfg.Created.Equal(created) ||
		c.User != "65532:65532" || !slices.Equal(c.Entrypoint, []string{"/app/shop"}) || c.WorkingDir != "/data" ||
		!slices.Equal(c.Env, []string{"TENON_PROFILE=prod"}) || len(c.ExposedPorts) != 1 ||
		c.Labels["org.opencontainers.image.version"] != "v1.2.0" || c.Labels["org.opencontainers.image.revision"] != "abc123" ||
		cfg.RootFS.Type != "layers" || len(cfg.RootFS.DiffIDs) != 1 {
		t.Errorf("config %s", img.Config.Data)
	}
	var m struct {
		Config struct {
			Digest string `json:"digest"`
		} `json:"config"`
		Layers []struct {
			Digest string `json:"digest"`
		} `json:"layers"`
	}
	if err := json.Unmarshal(img.Manifest.Data, &m); err != nil {
		t.Fatal(err)
	}
	if m.Config.Digest != img.Config.Digest || m.Layers[0].Digest != img.Layers[0].Digest || img.Manifest.Digest != Digest(img.Manifest.Data) {
		t.Errorf("manifest %s", img.Manifest.Data)
	}
	again, _ := Build(spec(), armv7)
	if again.Manifest.Digest != img.Manifest.Digest {
		t.Error("the same spec gives another image")
	}
}

func TestBuildOnBase(t *testing.T) {
	base, err := Build(spec(), armv7)
	if err != nil {
		t.Fatal(err)
	}
	s := spec()
	s.Binary = []byte("new binary")
	s.Base = &base
	img, err := Build(s, armv7)
	if err != nil {
		t.Fatal(err)
	}
	if len(img.Layers) != 2 || img.Layers[0].Digest != base.Layers[0].Digest {
		t.Fatalf("layers %+v", img.Layers)
	}
	e := layerEntries(t, img.Layers[1])
	if len(e) != 2 || e["app/shop"].data != "new binary" {
		t.Errorf("our layer %+v", e)
	}
	var cfg struct {
		RootFS struct {
			DiffIDs []string `json:"diff_ids"`
		} `json:"rootfs"`
	}
	if err := json.Unmarshal(img.Config.Data, &cfg); err != nil || len(cfg.RootFS.DiffIDs) != 2 {
		t.Errorf("config %s %v", img.Config.Data, err)
	}
}

func TestIndex(t *testing.T) {
	amd, _ := Build(spec(), project.Target{OS: "linux", Arch: "amd64"})
	arm, _ := Build(spec(), armv7)
	idx := Index([]Image{amd, arm})
	var v struct {
		MediaType string `json:"mediaType"`
		Manifests []struct {
			Digest   string `json:"digest"`
			Platform struct {
				Architecture string `json:"architecture"`
				OS           string `json:"os"`
				Variant      string `json:"variant"`
			} `json:"platform"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal(idx.Data, &v); err != nil {
		t.Fatal(err)
	}
	if v.MediaType != MediaTypeIndex || len(v.Manifests) != 2 || v.Manifests[1].Digest != arm.Manifest.Digest ||
		v.Manifests[1].Platform.Architecture != "arm" || v.Manifests[1].Platform.Variant != "v7" || v.Manifests[0].Platform.OS != "linux" {
		t.Errorf("index %s", idx.Data)
	}
}
