// Package oci builds container images without a container engine: a
// layer, a config and a manifest per platform, an index over them,
// written as an OCI layout, a docker load archive, or pushed to a
// registry.
package oci

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/release"
)

// Media types of the OCI image specification.
const (
	MediaTypeIndex     = "application/vnd.oci.image.index.v1+json"
	MediaTypeManifest  = "application/vnd.oci.image.manifest.v1+json"
	MediaTypeConfig    = "application/vnd.oci.image.config.v1+json"
	MediaTypeLayerGzip = "application/vnd.oci.image.layer.v1.tar+gzip"
	// MediaTypeEmpty is the config of an artifact that has none: {}.
	MediaTypeEmpty = "application/vnd.oci.empty.v1+json"
)

// The user the application runs as, and its home: the working directory.
const (
	uid     = 65532
	dataDir = "/data"
)

// Blob is content addressed by its digest.
type Blob struct {
	MediaType string
	Digest    string
	Data      []byte
}

// Digest is the sha256 digest of b, as sha256:<hex>.
func Digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// NewBlob returns data as a blob of the media type.
func NewBlob(mediaType string, data []byte) Blob {
	return Blob{MediaType: mediaType, Digest: Digest(data), Data: data}
}

// Image is the image of one platform.
type Image struct {
	Platform project.Target
	Config   Blob
	Manifest Blob
	Layers   []Blob
}

// Spec says what goes into an image.
type Spec struct {
	// Name names the binary: /app/<name>.
	Name string
	// Version, Revision and Source fill the OCI labels; Created is the
	// one time written.
	Version, Revision, Source string
	Created                   time.Time
	// Binary is the application, built for the platform.
	Binary []byte
	// CABundle is /etc/ssl/certs/ca-certificates.crt of a scratch image.
	CABundle []byte
	// Base is the image the binary is added to; nil for scratch.
	Base *Image
}

// ScratchFiles are the files a scratch image needs besides the binary:
// CA certificates, the nonroot user, /tmp and the writable /data.
func ScratchFiles(caBundle []byte) []release.File {
	files := []release.File{
		{Name: "etc", Mode: fs.ModeDir | 0o755},
		{Name: "etc/passwd", Mode: 0o644, Data: []byte("root:x:0:0:root:/root:/sbin/nologin\nnonroot:x:65532:65532:nonroot:/data:/sbin/nologin\n")},
		{Name: "etc/group", Mode: 0o644, Data: []byte("root:x:0:\nnonroot:x:65532:\n")},
		{Name: "tmp", Mode: fs.ModeDir | fs.ModeSticky | 0o777},
		{Name: "data", Mode: fs.ModeDir | 0o755, UID: uid, GID: uid},
	}
	if caBundle != nil {
		files = append(files,
			release.File{Name: "etc/ssl", Mode: fs.ModeDir | 0o755},
			release.File{Name: "etc/ssl/certs", Mode: fs.ModeDir | 0o755},
			release.File{Name: "etc/ssl/certs/ca-certificates.crt", Mode: 0o644, Data: caBundle})
	}
	return files
}

// descriptor points at a blob.
type descriptor struct {
	MediaType string `json:"mediaType"`
	Digest    string `json:"digest"`
	Size      int64  `json:"size"`
	// ArtifactType is set on a referrer listed in an index.
	ArtifactType string            `json:"artifactType,omitempty"`
	Platform     *platform         `json:"platform,omitempty"`
	Annotations  map[string]string `json:"annotations,omitempty"`
}

func (b Blob) descriptor() descriptor {
	return descriptor{MediaType: b.MediaType, Digest: b.Digest, Size: int64(len(b.Data))}
}

type platform struct {
	Architecture string `json:"architecture"`
	OS           string `json:"os"`
	Variant      string `json:"variant,omitempty"`
}

// platformOf is the OCI platform of a target: arm64 levels v8.x are v8.
func platformOf(t project.Target) platform {
	v := t.Variant
	if t.Arch == "arm64" && v != "" {
		v, _, _ = strings.Cut(v, ".")
	}
	return platform{Architecture: t.Arch, OS: t.OS, Variant: v}
}

type manifest struct {
	SchemaVersion int          `json:"schemaVersion"`
	MediaType     string       `json:"mediaType"`
	ArtifactType  string       `json:"artifactType,omitempty"`
	Config        descriptor   `json:"config"`
	Layers        []descriptor `json:"layers"`
	Subject       *descriptor  `json:"subject,omitempty"`
}

// Referrer is an artifact that refers to a manifest, its subject: an
// SBOM or a signature of an image.
type Referrer struct {
	// ArtifactType is the media type of the artifact.
	ArtifactType string
	// Manifest is the referrer's manifest, Blobs its empty config and the
	// artifact.
	Manifest Blob
	Blobs    []Blob
}

// NewReferrer returns the OCI 1.1 artifact manifest of artifact, with
// subject as its subject: the manifest declares artifactType, and the
// artifact is its one layer, of mediaType.
func NewReferrer(artifactType, mediaType string, artifact []byte, subject Blob) Referrer {
	empty := NewBlob(MediaTypeEmpty, []byte("{}"))
	layer := NewBlob(mediaType, artifact)
	sub := subject.descriptor()
	m := manifest{SchemaVersion: 2, MediaType: MediaTypeManifest, ArtifactType: artifactType,
		Config: empty.descriptor(), Layers: []descriptor{layer.descriptor()}, Subject: &sub}
	return Referrer{ArtifactType: artifactType, Manifest: NewBlob(MediaTypeManifest, marshal(m)), Blobs: []Blob{empty, layer}}
}

type index struct {
	SchemaVersion int          `json:"schemaVersion"`
	MediaType     string       `json:"mediaType"`
	Manifests     []descriptor `json:"manifests"`
}

// imageConfig is the config blob; base configs are read into it, so
// fields it does not know are dropped from a base.
type imageConfig struct {
	Created      time.Time      `json:"created"`
	Architecture string         `json:"architecture"`
	OS           string         `json:"os"`
	Variant      string         `json:"variant,omitempty"`
	Config       runConfig      `json:"config"`
	RootFS       rootFS         `json:"rootfs"`
	History      []historyEntry `json:"history,omitempty"`
}

type runConfig struct {
	User         string              `json:"User,omitempty"`
	ExposedPorts map[string]struct{} `json:"ExposedPorts,omitempty"`
	Env          []string            `json:"Env,omitempty"`
	Entrypoint   []string            `json:"Entrypoint,omitempty"`
	Cmd          []string            `json:"Cmd,omitempty"`
	Volumes      map[string]struct{} `json:"Volumes,omitempty"`
	WorkingDir   string              `json:"WorkingDir,omitempty"`
	Labels       map[string]string   `json:"Labels,omitempty"`
	StopSignal   string              `json:"StopSignal,omitempty"`
}

type rootFS struct {
	Type    string   `json:"type"`
	DiffIDs []string `json:"diff_ids"`
}

type historyEntry struct {
	Created   time.Time `json:"created"`
	CreatedBy string    `json:"created_by,omitempty"`
}

func marshal(v any) []byte {
	b, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		panic(err) // only fixed types are marshaled
	}
	return b
}

// layer writes files as a gzip layer and returns it with its diff id,
// the digest of the uncompressed tar.
func layer(files []release.File, mtime time.Time) (Blob, string, error) {
	var tarBuf bytes.Buffer
	if err := release.WriteTar(&tarBuf, files, mtime); err != nil {
		return Blob{}, "", err
	}
	var gz bytes.Buffer
	zw, err := gzip.NewWriterLevel(&gz, gzip.BestCompression)
	if err != nil {
		return Blob{}, "", err
	}
	zw.ModTime = mtime
	if _, err := zw.Write(tarBuf.Bytes()); err != nil {
		return Blob{}, "", err
	}
	if err := zw.Close(); err != nil {
		return Blob{}, "", err
	}
	return NewBlob(MediaTypeLayerGzip, gz.Bytes()), Digest(tarBuf.Bytes()), nil
}

// Build makes the image of s for a linux platform.
func Build(s Spec, t project.Target) (Image, error) {
	if t.OS != "linux" {
		return Image{}, fmt.Errorf("image for %s: images hold linux binaries", t)
	}
	files := []release.File{
		{Name: "app", Mode: fs.ModeDir | 0o755},
		{Name: "app/" + s.Name, Mode: 0o755, Data: s.Binary},
	}
	cfg := imageConfig{RootFS: rootFS{Type: "layers"}}
	var layers []Blob
	if s.Base == nil {
		files = append(files, ScratchFiles(s.CABundle)...)
	} else {
		if err := json.Unmarshal(s.Base.Config.Data, &cfg); err != nil {
			return Image{}, fmt.Errorf("base image config: %w", err)
		}
		layers = append(layers, s.Base.Layers...)
	}
	l, diffID, err := layer(files, s.Created)
	if err != nil {
		return Image{}, err
	}
	layers = append(layers, l)
	p := platformOf(t)
	cfg.Created, cfg.Architecture, cfg.OS, cfg.Variant = s.Created, p.Architecture, p.OS, p.Variant
	cfg.RootFS.DiffIDs = append(cfg.RootFS.DiffIDs, diffID)
	cfg.History = append(cfg.History, historyEntry{Created: s.Created, CreatedBy: "tenon release"})
	rc := &cfg.Config
	rc.User = fmt.Sprintf("%d:%d", uid, uid)
	rc.Entrypoint, rc.Cmd = []string{"/app/" + s.Name}, nil
	if s.Base == nil {
		rc.WorkingDir = dataDir
	}
	rc.Env = setEnv(rc.Env, "TENON_PROFILE=prod")
	if rc.ExposedPorts == nil {
		rc.ExposedPorts = map[string]struct{}{}
	}
	rc.ExposedPorts["8080/tcp"] = struct{}{}
	if rc.Labels == nil {
		rc.Labels = map[string]string{}
	}
	for k, v := range map[string]string{
		"title": s.Name, "version": s.Version, "revision": s.Revision, "source": s.Source,
		"created": s.Created.Format(time.RFC3339),
	} {
		if v != "" {
			rc.Labels["org.opencontainers.image."+k] = v
		}
	}
	config := NewBlob(MediaTypeConfig, marshal(cfg))
	m := manifest{SchemaVersion: 2, MediaType: MediaTypeManifest, Config: config.descriptor()}
	for _, l := range layers {
		m.Layers = append(m.Layers, l.descriptor())
	}
	return Image{Platform: t, Config: config, Manifest: NewBlob(MediaTypeManifest, marshal(m)), Layers: layers}, nil
}

// setEnv sets KEY=value in env, replacing an earlier KEY.
func setEnv(env []string, kv string) []string {
	key, _, _ := strings.Cut(kv, "=")
	out := env[:0:0]
	for _, e := range env {
		if k, _, _ := strings.Cut(e, "="); k != key {
			out = append(out, e)
		}
	}
	return append(out, kv)
}

// Index is the image index over images, one manifest per platform.
func Index(images []Image) Blob {
	idx := index{SchemaVersion: 2, MediaType: MediaTypeIndex}
	for _, img := range images {
		d := img.Manifest.descriptor()
		p := platformOf(img.Platform)
		d.Platform = &p
		idx.Manifests = append(idx.Manifests, d)
	}
	return NewBlob(MediaTypeIndex, marshal(idx))
}
