package mail

import (
	"bytes"
	_ "embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	texttemplate "text/template"
)

// themeConfig is mail.theme: the look of the blocks.
type themeConfig struct {
	// Name is the name shown at the top of each message; "" means the
	// display name of mail.from.
	Name string `cfg:"name"`
	// Logo is the URL of an image shown at the top of each message.
	Logo string `cfg:"logo"`
	// Color is the color of buttons and links, as #rrggbb.
	Color string `cfg:"color" default:"#2563eb"`
	// Background is the color around the message, as #rrggbb.
	Background string `cfg:"background" default:"#f4f4f5"`
	// Text is the color of the text, as #rrggbb.
	Text string `cfg:"text" default:"#18181b"`
}

var colorRE = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// check refuses colors that are not #rrggbb: they go into styles.
func (t themeConfig) check() error {
	for _, c := range []struct{ key, v string }{{"color", t.Color}, {"background", t.Background}, {"text", t.Text}} {
		if !colorRE.MatchString(c.v) {
			return fmt.Errorf("mail.theme.%s: %q is not a color such as #2563eb", c.key, c.v)
		}
	}
	return nil
}

//go:embed blocks.html
var blocksHTML string

// templates are the templates of the mail directory.
type templates struct {
	fsys fs.FS
	html map[string]*template.Template
	text map[string]*texttemplate.Template
}

// loadTemplates parses every <name>.html of fsys, with the blocks, and
// every <name>.txt.
func loadTemplates(fsys fs.FS, theme themeConfig) (*templates, error) {
	if err := theme.check(); err != nil {
		return nil, err
	}
	base, err := template.New("blocks").Option("missingkey=error").Funcs(template.FuncMap{
		"args":  args,
		"theme": func() themeConfig { return theme },
	}).Parse(blocksHTML)
	if err != nil {
		return nil, err
	}
	ts := &templates{fsys: fsys, html: map[string]*template.Template{}, text: map[string]*texttemplate.Template{}}
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("mail: templates: %w", err)
	}
	for _, e := range entries {
		file := e.Name()
		if e.IsDir() {
			continue
		}
		src, err := fs.ReadFile(fsys, file)
		if err != nil {
			return nil, fmt.Errorf("mail: %w", err)
		}
		switch ext := path.Ext(file); ext {
		case ".html":
			t, err := template.Must(base.Clone()).New(file).Parse(string(src))
			if err != nil {
				return nil, fmt.Errorf("mail: %w", err)
			}
			if t.Lookup("subject") == nil || t.Lookup("content") == nil {
				return nil, fmt.Errorf("mail: %s: define both \"subject\" and \"content\"", file)
			}
			ts.html[strings.TrimSuffix(file, ext)] = t
		case ".txt":
			t, err := texttemplate.New(file).Option("missingkey=error").Parse(string(src))
			if err != nil {
				return nil, fmt.Errorf("mail: %w", err)
			}
			ts.text[strings.TrimSuffix(file, ext)] = t
		}
	}
	for name := range ts.text {
		if _, ok := ts.html[name]; !ok {
			return nil, fmt.Errorf("mail: %s.txt has no %s.html: a text part belongs to an HTML template", name, name)
		}
	}
	return ts, nil
}

// args builds the map a block gets: {{template "button" args "Label"
// "Confirm" "URL" .URL}}.
func args(kv ...any) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, errors.New("args: odd number of arguments")
	}
	m := make(map[string]any, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			return nil, fmt.Errorf("args: key %v is not a string", kv[i])
		}
		m[k] = kv[i+1]
	}
	return m, nil
}

// render renders the template name with data.
func (ts *templates) render(name string, data any) (subject, htmlOut, text string, err error) {
	t, ok := ts.html[name]
	if !ok {
		return "", "", "", fmt.Errorf("mail: no template %q (mail/%s.html)", name, name)
	}
	var b bytes.Buffer
	if err := t.ExecuteTemplate(&b, "subject", data); err != nil {
		return "", "", "", fmt.Errorf("mail: %s: %w", name, err)
	}
	subject = strings.TrimSpace(html.UnescapeString(b.String()))
	if err := header("subject", subject); err != nil {
		return "", "", "", fmt.Errorf("%w (template %s)", err, name)
	}
	b.Reset()
	if err := t.ExecuteTemplate(&b, "layout", data); err != nil {
		return "", "", "", fmt.Errorf("mail: %s: %w", name, err)
	}
	htmlOut = b.String()
	if tt, ok := ts.text[name]; ok {
		b.Reset()
		if err := tt.Execute(&b, data); err != nil {
			return "", "", "", fmt.Errorf("mail: %s.txt: %w", name, err)
		}
		text = b.String()
	} else {
		text = textFromHTML(htmlOut)
	}
	return subject, htmlOut, text, nil
}

// names returns the names of the templates, sorted.
func (ts *templates) names() []string {
	out := make([]string, 0, len(ts.html))
	for n := range ts.html {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// sample returns the preview data of a template, from
// <name>.sample.json; nil when there is none.
func (ts *templates) sample(name string) (any, error) {
	file := name + ".sample.json"
	b, err := fs.ReadFile(ts.fsys, file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("mail: %w", err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return nil, fmt.Errorf("mail: %s: %w", file, err)
	}
	return v, nil
}
