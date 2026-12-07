package mail

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

var testTheme = themeConfig{Name: "Shop", Color: "#2563eb", Background: "#f4f4f5", Text: "#18181b"}

func testTemplates(t *testing.T) *templates {
	t.Helper()
	ts, err := loadTemplates(os.DirFS("testdata/mail"), testTheme)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

var zoe = map[string]any{"Name": "Zoë", "URL": "https://x.test/c?a=1&b=2"}

func TestRender(t *testing.T) {
	subject, html, text, err := testTemplates(t).render("welcome", zoe)
	if err != nil {
		t.Fatal(err)
	}
	if subject != "Welcome, Zoë" {
		t.Errorf("subject %q", subject)
	}
	for _, want := range []string{`href="https://x.test/c?a=1&amp;b=2"`, "#2563eb", "Hello Zoë, thanks for joining.", ">Confirm<",
		`src="https://x.test/logo.png"`, "Left side", "Right side", "You get this e-mail", "<!DOCTYPE html>", `width="600"`} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
	if text != "Welcome, Zoë\n\nConfirm: https://x.test/c?a=1&b=2\n" {
		t.Errorf("text %q", text)
	}
}

func TestRenderDerivedText(t *testing.T) {
	_, html, text, err := testTemplates(t).render("plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	if text != textFromHTML(html) || !strings.Contains(text, "Just text") {
		t.Errorf("text %q", text)
	}
}

func TestRenderEscapes(t *testing.T) {
	ts := testTemplates(t)
	_, html, _, err := ts.render("welcome", map[string]any{"Name": "<script>x</script>", "URL": "https://x.test"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "<script>") || !strings.Contains(html, "&lt;script&gt;") {
		t.Error("name not escaped")
	}
	if _, _, _, err := ts.render("welcome", map[string]any{"Name": "Zoë\nBcc: x@evil", "URL": "https://x.test"}); err == nil || !strings.Contains(err.Error(), "line break") {
		t.Errorf("subject with a line break: %v", err)
	}
	if _, _, _, err := ts.render("nope", nil); err == nil || !strings.Contains(err.Error(), "nope") {
		t.Errorf("unknown template: %v", err)
	}
	if _, _, _, err := ts.render("welcome", map[string]any{"URL": "https://x.test"}); err == nil {
		t.Error("missing key rendered")
	}
}

func TestButtonRefusesJavascriptURL(t *testing.T) {
	_, html, _, err := testTemplates(t).render("welcome", map[string]any{"Name": "Z", "URL": "javascript:alert(1)"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, "javascript:") || !strings.Contains(html, "#ZgotmplZ") {
		t.Error("javascript: URL kept")
	}
}

func TestLoadErrors(t *testing.T) {
	broken := fstest.MapFS{"broken.html": {Data: []byte(`{{define "subject"}}x{{end}}{{define "content"}}{{.X{{end}}`)}}
	if _, err := loadTemplates(broken, testTheme); err == nil || !strings.Contains(err.Error(), "broken.html") {
		t.Errorf("broken template: %v", err)
	}
	orphan := fstest.MapFS{"welcom.txt": {Data: []byte("x")}}
	if _, err := loadTemplates(orphan, testTheme); err == nil || !strings.Contains(err.Error(), "welcom.txt") {
		t.Errorf("text without html: %v", err)
	}
	noSubject := fstest.MapFS{"a.html": {Data: []byte(`{{define "content"}}x{{end}}`)}}
	if _, err := loadTemplates(noSubject, testTheme); err == nil || !strings.Contains(err.Error(), "subject") {
		t.Errorf("no subject: %v", err)
	}
	for _, c := range []string{"red; x", "#12345", "url(x)"} {
		th := testTheme
		th.Color = c
		if _, err := loadTemplates(fstest.MapFS{}, th); err == nil || !strings.Contains(err.Error(), "mail.theme.color") {
			t.Errorf("color %q: %v", c, err)
		}
	}
	th := testTheme
	th.Background = "blue"
	if _, err := loadTemplates(fstest.MapFS{}, th); err == nil || !strings.Contains(err.Error(), "mail.theme.background") {
		t.Errorf("background: %v", err)
	}
}

func TestSample(t *testing.T) {
	ts := testTemplates(t)
	d, err := ts.sample("welcome")
	if err != nil || !reflect.DeepEqual(d, map[string]any{"Name": "Zoë", "URL": "https://x.test/c?a=1&b=2"}) {
		t.Errorf("sample %v %v", d, err)
	}
	if d, err := ts.sample("plain"); d != nil || err != nil {
		t.Errorf("no sample: %v %v", d, err)
	}
	bad, err := loadTemplates(fstest.MapFS{
		"a.html":        {Data: []byte(`{{define "subject"}}x{{end}}{{define "content"}}x{{end}}`)},
		"a.sample.json": {Data: []byte(`{"Name":`)},
	}, testTheme)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bad.sample("a"); err == nil || !strings.Contains(err.Error(), "a.sample.json") {
		t.Errorf("bad sample: %v", err)
	}
}

func TestNames(t *testing.T) {
	if got := testTemplates(t).names(); !reflect.DeepEqual(got, []string{"plain", "welcome"}) {
		t.Errorf("names %v", got)
	}
}
