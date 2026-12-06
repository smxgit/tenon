package project

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func write(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const gomod = "module example.com/shop/v2\n\ngo 1.27\n"

func TestLoadDefaults(t *testing.T) {
	p, err := Load(write(t, map[string]string{"go.mod": gomod}))
	if err != nil {
		t.Fatal(err)
	}
	host := Target{OS: runtime.GOOS, Arch: runtime.GOARCH}
	if p.Module != "example.com/shop/v2" || p.Name != "shop" || p.Build.Main != "." || !p.Build.TZData ||
		p.Build.MaxSize != 0 || !slices.Equal(p.Build.Targets, []Target{host}) {
		t.Fatalf("%+v", p)
	}
}

func TestLoadFull(t *testing.T) {
	p, err := Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": `
name: boutique
build:
  main: ./cmd/shop
  max-size: 25MB
  tags: [netgo]
  tzdata: false
  targets: [linux/amd64, linux/arm/v7, windows/arm64]
  outputs:
    archives: { formats: [tar.gz, zip] }
`}))
	if err != nil {
		t.Fatal(err)
	}
	b := p.Build
	want := []Target{{"linux", "amd64", ""}, {"linux", "arm", "v7"}, {"windows", "arm64", ""}}
	if p.Name != "boutique" || b.Main != "./cmd/shop" || b.MaxSize != 25_000_000 || b.TZData ||
		!slices.Equal(b.Tags, []string{"netgo"}) || !slices.Equal(b.Targets, want) {
		t.Fatalf("%+v", p)
	}
	if b.Targets[1].String() != "linux/arm/v7" || b.Targets[1].Dir() != "linux_arm_v7" || b.Targets[0].Dir() != "linux_amd64" {
		t.Error(b.Targets[1].String(), b.Targets[1].Dir())
	}
}

func TestLoadErrors(t *testing.T) {
	for name, c := range map[string]struct{ yaml, want string }{
		"unknown":  {"buld:\n  main: .\n", `tenon.yaml:1: unknown key "buld"`},
		"nested":   {"build:\n  mian: .\n", `tenon.yaml:2: unknown key "mian"`},
		"sign":     {"build:\n  sign: true\n", "arrives in v0.7"},
		"target":   {"build:\n  targets: [linux]\n", `"linux"`},
		"variant":  {"build:\n  targets: [linux/amd64/v9]\n", `"linux/amd64/v9"`},
		"size":     {"build:\n  max-size: lots\n", "max-size"},
		"tzdata":   {"build:\n  tzdata: maybe\n", "tzdata"},
		"syntax":   {"build: [\n", "tenon.yaml"},
		"listtype": {"build:\n  targets: linux/amd64\n", "targets"},
	} {
		_, err := Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": c.yaml}))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
	if _, err := Load(t.TempDir()); err == nil || !strings.Contains(err.Error(), "go.mod") {
		t.Errorf("no go.mod: %v", err)
	}
}

func TestLoadMainRelative(t *testing.T) {
	for in, want := range map[string]string{"cmd/srv": "./cmd/srv", "./cmd/srv": "./cmd/srv", ".": ".", "../x": "../x"} {
		p, err := Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": "build:\n  main: " + in + "\n"}))
		if err != nil || p.Build.Main != want {
			t.Errorf("main %q: %q, %v; want %q", in, p.Build.Main, err, want)
		}
	}
}

func TestLoadBadName(t *testing.T) {
	for _, name := range []string{"../../evil", "a/b", `""`, ".hidden", "sp ace"} {
		_, err := Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": "name: " + name + "\n"}))
		if err == nil || !strings.Contains(err.Error(), "tenon.yaml:1: name") {
			t.Errorf("name %s: err = %v", name, err)
		}
	}
}

const targets = "  targets: [linux/amd64, linux/arm/v7, windows/amd64]\n"

func TestLoadOutputs(t *testing.T) {
	p, err := Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": "build:\n" + targets + `  outputs:
    archives: { formats: [zip] }
    image:
      repository: ghcr.io/acme/shop
      platforms: [linux/amd64]
      tags: [edge]
      ca-certificates: none
    dockerfile: true
`}))
	if err != nil {
		t.Fatal(err)
	}
	o := p.Build.Outputs
	if o.Archives == nil || !slices.Equal(o.Archives.Formats, []string{"zip"}) || !o.Dockerfile || o.Image == nil {
		t.Fatalf("%+v", o)
	}
	im := o.Image
	if im.Repository != "ghcr.io/acme/shop" || im.Base != "scratch" || im.CACertificates != "none" ||
		!slices.Equal(im.Platforms, []Target{{"linux", "amd64", ""}}) || !slices.Equal(im.Tags, []string{"edge"}) {
		t.Fatalf("%+v", im)
	}
}

func TestLoadOutputDefaults(t *testing.T) {
	p, err := Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": "build:\n" + targets +
		"  outputs:\n    archives:\n    image: { repository: shop }\n"}))
	if err != nil {
		t.Fatal(err)
	}
	o := p.Build.Outputs
	if o.Archives == nil || !slices.Equal(o.Archives.Formats, []string{"tar.gz", "zip"}) || o.Dockerfile {
		t.Fatalf("%+v", o)
	}
	if want := []Target{{"linux", "amd64", ""}, {"linux", "arm", "v7"}}; !slices.Equal(o.Image.Platforms, want) ||
		!slices.Equal(o.Image.Tags, []string{"{{version}}", "latest"}) || o.Image.Base != "scratch" {
		t.Fatalf("%+v", o.Image)
	}
	p, err = Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": "build:\n" + targets}))
	if err != nil || p.Build.Outputs.Archives != nil || p.Build.Outputs.Image != nil {
		t.Fatalf("no outputs: %+v %v", p.Build.Outputs, err)
	}
}

func TestLoadOutputErrors(t *testing.T) {
	for name, c := range map[string]struct{ out, want string }{
		"format":     {"archives: { formats: [rar] }", `"rar"`},
		"repository": {"image: { platforms: [linux/amd64] }", "repository"},
		"absent":     {"image: { repository: x, platforms: [linux/s390x] }", "linux/s390x"},
		"not linux":  {"image: { repository: x, platforms: [windows/amd64] }", "windows/amd64"},
		"dockerfile": {"dockerfile: maybe", "dockerfile"},
		"image key":  {"image: { repository: x, bse: scratch }", `unknown key "bse"`},
	} {
		_, err := Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": "build:\n" + targets + "  outputs:\n    " + c.out + "\n"}))
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "tenon.yaml:") {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
}

func TestLoadOutputReview(t *testing.T) {
	for name, c := range map[string]struct{ out, want string }{
		"empty formats":   {"archives: { formats: [] }", "formats"},
		"twice":           {"archives: { formats: [zip, zip] }", "twice"},
		"empty platforms": {"image: { repository: x, platforms: [] }", "platforms"},
		"base by tag":     {"image: { repository: x, base: alpine:3.21 }", "@sha256:"},
		"dockerfile only": {"dockerfile: true", "dockerfile"},
	} {
		_, err := Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": "build:\n" + targets + "  outputs:\n    " + c.out + "\n"}))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}
	dir := write(t, map[string]string{"go.mod": gomod, "tenon.yaml": "build:\n" + targets +
		"  outputs:\n    image: { repository: x, ca-certificates: certs/ca.pem, base: \"gcr.io/d/s@sha256:" + strings.Repeat("a", 64) + "\" }\n"})
	p, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "certs", "ca.pem"); p.Build.Outputs.Image.CACertificates != want {
		t.Errorf("ca-certificates = %q, want %q", p.Build.Outputs.Image.CACertificates, want)
	}
}

func TestLoadPackages(t *testing.T) {
	load := func(top, out string) (*Project, error) {
		return Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": top + "build:\n" + targets + "  outputs:\n" + out}))
	}
	p, err := load("", "    packages: { maintainer: \"A <a@b.c>\" }\n")
	if err != nil {
		t.Fatal(err)
	}
	pk := p.Build.Outputs.Packages
	if !slices.Equal(pk.Formats, []string{"deb", "rpm", "apk"}) || !pk.Service || pk.Description != "shop" || pk.Maintainer != "A <a@b.c>" {
		t.Errorf("defaults: %+v", pk)
	}
	p, err = load("release: { url: \"https://x/dl/{{version}}\" }\n",
		"    archives:\n    image: { repository: x }\n    installers: [homebrew, scoop, winget]\n    deploy: [kustomize, helm, compose, systemd, launchd]\n")
	if err != nil {
		t.Fatal(err)
	}
	// tenon ci fills release.url from the forge: installers load without it.
	if _, err := load("", "    archives:\n    installers: [homebrew]\n"); err != nil {
		t.Errorf("installers without release.url: %v", err)
	}
	if p.ReleaseURL != "https://x/dl/{{version}}" || len(p.Build.Outputs.Installers) != 3 || len(p.Build.Outputs.Deploy) != 5 {
		t.Errorf("release %q, installers %q, deploy %q", p.ReleaseURL, p.Build.Outputs.Installers, p.Build.Outputs.Deploy)
	}
	for _, c := range []struct{ top, out, want string }{
		{"", "    packages: {}\n", "maintainer"},
		{"", "    packages: { maintainer: m, formats: [msi] }\n", `"msi"`},
		{"", "    packages: { maintainer: m, formats: [deb, deb] }\n", "twice"},
		{"", "    packages: { maintainer: m, service: maybe }\n", "service"},
		{"release: { url: u }\n", "    installers: [homebrew]\n", "homebrew needs build.outputs.archives"},
		{"release: { url: u }\n", "    archives: { formats: [zip] }\n    installers: [homebrew]\n", "homebrew needs"},
		{"release: { url: u }\n", "    archives: { formats: [tar.gz] }\n    installers: [scoop]\n", "scoop needs"},
		{"release: { url: u }\n", "    archives:\n    installers: [chocolatey]\n", `"chocolatey"`},
		{"", "    deploy: [kustomize]\n", "kustomize needs build.outputs.image"},
		{"", "    deploy: [nomad]\n", `"nomad"`},
		{"", "    deploy: [systemd, systemd]\n", "twice"},
		{"release: { site: u }\n", "    archives:\n", `"site"`},
	} {
		if _, err := load(c.top, c.out); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s%s: err = %v, want %q", c.top, c.out, err, c.want)
		}
	}
}

func TestLoadAudit(t *testing.T) {
	load := func(y string) (*Project, error) {
		return Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": y}))
	}
	p, err := load("name: shop\n")
	if err != nil || p.Audit.FailOn != "reachable" || p.Audit.VulnDB != "" || p.Audit.Deny != nil {
		t.Fatalf("defaults: %+v, %v", p.Audit, err)
	}
	p, err = load(`audit:
  vulns:    { fail-on: any, db: "https://vuln.example" }
  licenses: { deny: [AGPL-3.0] }
  secrets:  { ignore: ["testdata/**"] }
`)
	if err != nil {
		t.Fatal(err)
	}
	if a := p.Audit; a.FailOn != "any" || a.VulnDB != "https://vuln.example" || !slices.Equal(a.Deny, []string{"AGPL-3.0"}) || !slices.Equal(a.Ignore, []string{"testdata/**"}) {
		t.Errorf("audit %+v", a)
	}
	for _, c := range []struct{ y, want string }{
		{"audit:\n  vulns: { fail-on: sometimes }\n", "want reachable, any or never"},
		{"audit:\n  vulns: { level: high }\n", `"level"`},
		{"audit:\n  licenses: { deny: AGPL-3.0 }\n", "want a list"},
		{"audit:\n  sbom: true\n", `"sbom"`},
	} {
		if _, err := load(c.y); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err %v, want %q", c.y, err, c.want)
		}
	}
}

func TestLoadSigning(t *testing.T) {
	load := func(y string) (*Project, error) {
		return Load(write(t, map[string]string{"go.mod": gomod, "tenon.yaml": y}))
	}
	p, err := load("release:\n  signing: { public-key: keys/tenon.pub, sigstore: true }\n")
	if err != nil || p.Signing.PublicKey != "keys/tenon.pub" || !p.Signing.Sigstore {
		t.Fatalf("%+v %v", p.Signing, err)
	}
	if p, err := load("name: shop\n"); err != nil || p.Signing.PublicKey != "" {
		t.Errorf("default %+v %v", p, err)
	}
	for _, c := range []struct{ y, want string }{
		{"release:\n  signing: { key: x }\n", `"key"`},
		{"release:\n  signing: { public-key: tenon.pub, sigstore: yes }\n", "want true or false"},
		{"release:\n  signing: { sigstore: true }\n", "public-key"},
	} {
		if _, err := load(c.y); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: err %v, want %q", c.y, err, c.want)
		}
	}
}
