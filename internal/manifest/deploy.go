package manifest

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"github.com/smxgit/tenon/internal/pkg"
)

// DNS is the name of the Kubernetes objects and Compose services:
// lowercase letters, digits and '-'.
func (d Data) DNS() string {
	var b strings.Builder
	for _, r := range strings.ToLower(d.Name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// Repository and Tag split the image.
func (d Data) Repository() string {
	i := strings.LastIndexByte(d.Image, ':')
	if i <= strings.LastIndexByte(d.Image, '/') {
		return d.Image
	}
	return d.Image[:i]
}

// Tag is the tag of the image.
func (d Data) Tag() string { return strings.TrimPrefix(d.Image, d.Repository()+":") }

// Label is the launchd label: the module path in reverse-DNS order,
// github.com/acme/shop is com.github.acme.shop.
func (d Data) Label() string {
	host, rest, _ := strings.Cut(d.Module, "/")
	if !strings.Contains(host, ".") {
		return "local." + d.DNS()
	}
	parts := strings.Split(host, ".")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	label := strings.Join(parts, ".")
	if rest != "" {
		label += "." + strings.ReplaceAll(rest, "/", ".")
	}
	return label
}

func xmlText(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// Deploy writes the deployment manifests of kinds (kustomize, helm,
// compose, systemd, launchd), by path under dist/deploy/.
func Deploy(d Data, kinds []string) (map[string][]byte, error) {
	out := map[string][]byte{}
	for _, k := range kinds {
		if d.Image == "" && (k == "kustomize" || k == "helm" || k == "compose") {
			return nil, fmt.Errorf("deploy: %s needs build.outputs.image", k)
		}
		var err error
		switch k {
		case "kustomize":
			err = tree(d, "kustomize", "kustomize", "{{", "}}", out)
		case "helm":
			// Helm templates are Go templates themselves: ours use [[ ]].
			err = tree(d, "helm", "helm/"+d.DNS(), "[[", "]]", out)
		case "compose":
			out["compose.yaml"], err = render("deploy/compose.yaml.tmpl", "{{", "}}", d)
		case "systemd":
			out["systemd/"+d.DNS()+".service"] = systemd(d)
		case "launchd":
			out["launchd/"+d.Label()+".plist"], err = render("deploy/launchd.plist.tmpl", "{{", "}}", d)
		default:
			err = fmt.Errorf("deploy: unknown %q", k)
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// tree renders every template under templates/deploy/<dir> to the same
// path under to, without the .tmpl suffix.
func tree(d Data, dir, to, left, right string, out map[string][]byte) error {
	root := "templates/deploy/" + dir
	return fs.WalkDir(templates, root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		rel := strings.TrimPrefix(p, root+"/")
		b, err := render(strings.TrimPrefix(p, "templates/"), left, right, d)
		if err != nil {
			return err
		}
		if len(bytes.TrimSpace(b)) == 0 {
			// The template does not apply to this project.
			return nil
		}
		out[path.Join(to, strings.TrimSuffix(rel, ".tmpl"))] = b
		return nil
	})
}

// systemd is the unit of a binary installed by hand in /usr/local/bin.
func systemd(d Data) []byte {
	m := pkg.Meta{Name: d.Name, Description: d.Summary(), Homepage: d.Homepage}
	p := m.Package()
	head := fmt.Sprintf(`# Written by tenon release: the service of %[2]s installed by hand. Packages
# (deb, rpm) install the same unit. As root:
#   install -m 0755 %[2]s /usr/local/bin/%[2]s
#   useradd --system --home-dir /var/lib/%[1]s --create-home --shell /usr/sbin/nologin %[1]s
#   install -d -m 0750 /etc/%[1]s && touch /etc/%[1]s/%[1]s.env   # TENON_ variables
#   install -m 0644 %[1]s.service /etc/systemd/system/
#   systemctl daemon-reload && systemctl enable --now %[1]s
`, p, d.Name)
	return append([]byte(head), pkg.Unit(m, "/usr/local/bin/"+d.Name)...)
}
