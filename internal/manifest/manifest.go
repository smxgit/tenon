// Package manifest writes the installer manifests (Homebrew, Scoop,
// winget) and deployment manifests (Kustomize, Helm, Compose, systemd,
// launchd) of a release, from templates.
package manifest

import (
	"bytes"
	"embed"
	"encoding/json/v2"
	"path"
	"strings"
	"text/template"
	"unicode"

	"github.com/smxgit/tenon/internal/project"
)

//go:embed all:templates
var templates embed.FS

// Asset is an archive of the release.
type Asset struct {
	Target project.Target
	// Name is the file name, SHA256 its hex digest.
	Name, SHA256 string
}

// Data is what the manifests are made from.
type Data struct {
	// Name names the binary; Module is the module path.
	Name, Module string
	// Version is the release tag, such as v1.2.0.
	Version string
	// Description, License, Homepage and Maintainer come from
	// build.outputs.packages, when set.
	Description, License, Homepage, Maintainer string
	// ReleaseURL is release.url, with {{version}} for the tag.
	ReleaseURL string
	// Image is the image of the release, repository:tag, or empty.
	Image string
	// Assets are the archives of the release.
	Assets []Asset
	// Migrations tells whether the project has a migrations/ directory.
	Migrations bool
	// Database is postgres, mysql or sqlite when the project uses that
	// starter.
	Database string
}

// Server tells a database server (postgres, mysql) from a file.
func (d Data) Server() bool { return d.Database == "postgres" || d.Database == "mysql" }

// SQLite tells whether the database is a file of the pod: one replica,
// on a volume.
func (d Data) SQLite() bool { return d.Database == "sqlite" }

// Plain is the version without its leading v.
func (d Data) Plain() string { return strings.TrimPrefix(d.Version, "v") }

// URL is where an asset is downloaded.
func (d Data) URL(a Asset) string {
	return strings.TrimSuffix(strings.ReplaceAll(d.ReleaseURL, "{{version}}", d.Version), "/") + "/" + a.Name
}

// Publisher is the name part of the maintainer, or the project name.
func (d Data) Publisher() string {
	name, _, _ := strings.Cut(d.Maintainer, "<")
	if name = strings.TrimSpace(name); name == "" {
		return d.Name
	}
	return name
}

// Summary is the description on one line, or the name.
func (d Data) Summary() string {
	if s := strings.Join(strings.Fields(d.Description), " "); s != "" {
		return s
	}
	return d.Name
}

// camel writes a name in CamelCase, dropping what is not a letter or
// digit: my-shop is MyShop.
func camel(s string) string {
	var b strings.Builder
	up := true
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			up = true
			continue
		}
		if up {
			r = unicode.ToUpper(r)
			up = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// quote writes a double-quoted string that YAML reads back as is.
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// rubyQuote writes a double-quoted Ruby string, without interpolation.
func rubyQuote(s string) string {
	return strings.ReplaceAll(quote(s), "#", `\#`)
}

var funcs = template.FuncMap{"quote": quote, "ruby": rubyQuote, "camel": camel, "upper": strings.ToUpper, "xml": xmlText}

// render executes a template of templates/ with data.
func render(name, left, right string, data any) ([]byte, error) {
	t, err := template.New(name).Delims(left, right).Funcs(funcs).ParseFS(templates, "templates/"+name)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, path.Base(name), data); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
