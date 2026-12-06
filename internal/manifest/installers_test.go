package manifest

import (
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/project"
	"github.com/smxgit/tenon/internal/yaml"
)

const hexA, hexB = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func data() Data {
	return Data{
		Name: "shop", Module: "github.com/acme/shop", Version: "v1.2.0", Description: `The "shop": #1`,
		License: "Apache-2.0", Homepage: "https://acme.example", Maintainer: "Acme Corp <ops@acme.example>",
		ReleaseURL: "https://github.com/acme/shop/releases/download/{{version}}", Image: "ghcr.io/acme/shop:v1.2.0",
		Assets: []Asset{
			{project.Target{OS: "darwin", Arch: "arm64"}, "shop_1.2.0_darwin_arm64.tar.gz", hexA},
			{project.Target{OS: "linux", Arch: "amd64"}, "shop_1.2.0_linux_amd64.tar.gz", hexB},
			{project.Target{OS: "windows", Arch: "amd64"}, "shop_1.2.0_windows_amd64.zip", hexA},
			{project.Target{OS: "windows", Arch: "arm64"}, "shop_1.2.0_windows_arm64.zip", hexB},
		},
	}
}

func TestInstallers(t *testing.T) {
	files, err := Installers(data(), []string{"homebrew", "scoop", "winget"})
	if err != nil {
		t.Fatal(err)
	}
	rb := string(files["homebrew/shop.rb"])
	for _, want := range []string{"class Shop < Formula\n", `desc "The \"shop\": \#1"`, `version "1.2.0"`, "on_macos do", "on_linux do", "on_arm do", "on_intel do",
		`url "https://github.com/acme/shop/releases/download/v1.2.0/shop_1.2.0_darwin_arm64.tar.gz"`, `sha256 "` + hexA + `"`, `bin.install "shop"`} {
		if !strings.Contains(rb, want) {
			t.Errorf("formula lacks %q:\n%s", want, rb)
		}
	}
	if strings.Count(rb, "on_intel do") != 1 {
		t.Errorf("one intel archive, one block:\n%s", rb)
	}
	var scoop struct {
		Version      string `json:"version"`
		Bin          string `json:"bin"`
		Architecture map[string]struct {
			URL  string `json:"url"`
			Hash string `json:"hash"`
		} `json:"architecture"`
	}
	if err := json.Unmarshal(files["scoop/shop.json"], &scoop, json.RejectUnknownMembers(false)); err != nil {
		t.Fatalf("%v\n%s", err, files["scoop/shop.json"])
	}
	if scoop.Version != "1.2.0" || scoop.Bin != "shop.exe" || scoop.Architecture["64bit"].Hash != hexA ||
		!strings.HasSuffix(scoop.Architecture["arm64"].URL, "/v1.2.0/shop_1.2.0_windows_arm64.zip") {
		t.Errorf("scoop %+v", scoop)
	}
	for _, name := range []string{"winget/AcmeCorp.Shop.yaml", "winget/AcmeCorp.Shop.installer.yaml", "winget/AcmeCorp.Shop.locale.en-US.yaml"} {
		n, err := yaml.Parse(files[name])
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, files[name])
		}
		got := map[string]string{}
		for _, p := range n.Pairs {
			got[p.Key] = p.Value.Value
		}
		if got["PackageIdentifier"] != "AcmeCorp.Shop" || got["PackageVersion"] != "1.2.0" || got["ManifestVersion"] != "1.6.0" {
			t.Errorf("%s: %v", name, got)
		}
	}
	inst := string(files["winget/AcmeCorp.Shop.installer.yaml"])
	for _, want := range []string{"InstallerType: zip", "NestedInstallerType: portable", "RelativeFilePath: shop.exe", "Architecture: x64", "Architecture: arm64", "InstallerSha256: " + strings.ToUpper(hexA)} {
		if !strings.Contains(inst, want) {
			t.Errorf("winget installer lacks %q:\n%s", want, inst)
		}
	}
	d := data()
	d.Assets = d.Assets[2:]
	if _, err := Installers(d, []string{"homebrew"}); err == nil || !strings.Contains(err.Error(), "darwin or linux") {
		t.Errorf("homebrew without its archives: %v", err)
	}
	d.Assets = data().Assets[:2]
	if _, err := Installers(d, []string{"winget"}); err == nil || !strings.Contains(err.Error(), "windows") {
		t.Errorf("winget without its archives: %v", err)
	}
}
