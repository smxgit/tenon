package manifest

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Installers writes the manifests of kinds (homebrew, scoop, winget), by
// path under dist/installers/.
func Installers(d Data, kinds []string) (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, k := range kinds {
		var err error
		switch k {
		case "homebrew":
			err = homebrew(d, out)
		case "scoop":
			err = scoop(d, out)
		case "winget":
			err = winget(d, out)
		default:
			err = fmt.Errorf("installers: unknown %q", k)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// archives are the assets of oses whose name ends with ext, by arch
// among the keys of arches, mapped to their name for the installer.
func archives(d Data, ext string, oses []string, arches map[string]string) []named {
	var out []named
	for _, a := range d.Assets {
		if arch, ok := arches[a.Target.Arch]; ok && a.Target.Variant == "" && slices.Contains(oses, a.Target.OS) && strings.HasSuffix(a.Name, ext) {
			out = append(out, named{Asset: a, Arch: arch, URL: d.URL(a)})
		}
	}
	slices.SortFunc(out, func(x, y named) int { return strings.Compare(x.Target.String(), y.Target.String()) })
	return out
}

// named is an asset with its URL and its architecture as an installer
// names it.
type named struct {
	Asset
	Arch, URL string
}

func homebrew(d Data, out map[string][]byte) error {
	as := archives(d, ".tar.gz", []string{"darwin", "linux"}, map[string]string{"amd64": "intel", "arm64": "arm"})
	if len(as) == 0 {
		return errors.New("installers: homebrew needs a tar.gz archive of a darwin or linux target, amd64 or arm64")
	}
	byOS := map[string][]named{}
	for _, a := range as {
		byOS[a.Target.OS] = append(byOS[a.Target.OS], a)
	}
	b, err := render("homebrew.rb.tmpl", "{{", "}}", struct {
		Data
		Mac, Linux []named
	}{d, byOS["darwin"], byOS["linux"]})
	if err != nil {
		return err
	}
	out["homebrew/"+d.Name+".rb"] = b
	return nil
}

func windows(d Data, kind string, arches map[string]string) ([]named, error) {
	as := archives(d, ".zip", []string{"windows"}, arches)
	if len(as) == 0 {
		return nil, fmt.Errorf("installers: %s needs a zip archive of a windows target", kind)
	}
	return as, nil
}

func scoop(d Data, out map[string][]byte) error {
	as, err := windows(d, "scoop", map[string]string{"amd64": "64bit", "386": "32bit", "arm64": "arm64"})
	if err != nil {
		return err
	}
	type arch struct {
		URL  string `json:"url"`
		Hash string `json:"hash"`
	}
	m := struct {
		Version      string          `json:"version"`
		Description  string          `json:"description"`
		Homepage     string          `json:"homepage,omitempty"`
		License      string          `json:"license,omitempty"`
		Architecture map[string]arch `json:"architecture"`
		Bin          string          `json:"bin"`
	}{d.Plain(), d.Summary(), d.Homepage, d.License, map[string]arch{}, d.Name + ".exe"}
	for _, a := range as {
		m.Architecture[a.Arch] = arch{a.URL, a.SHA256}
	}
	b, err := json.Marshal(m, json.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	out["scoop/"+d.Name+".json"] = append(b, '\n')
	return nil
}

func winget(d Data, out map[string][]byte) error {
	as, err := windows(d, "winget", map[string]string{"amd64": "x64", "386": "x86", "arm64": "arm64"})
	if err != nil {
		return err
	}
	id := camel(d.Publisher()) + "." + camel(d.Name)
	v := struct {
		Data
		ID     string
		Assets []named
	}{d, id, as}
	for suffix, tmpl := range map[string]string{"": "winget.version.yaml.tmpl", ".installer": "winget.installer.yaml.tmpl", ".locale.en-US": "winget.locale.yaml.tmpl"} {
		b, err := render(tmpl, "{{", "}}", v)
		if err != nil {
			return err
		}
		out["winget/"+id+suffix+".yaml"] = b
	}
	return nil
}
