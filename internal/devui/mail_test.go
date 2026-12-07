package devui

import (
	"net/url"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/devmail"
)

const rawMail = "From: \"Shop\" <shop@example.com>\r\n" +
	"To: zoe@example.com\r\n" +
	"Subject: Welcome, Zoe\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: multipart/mixed; boundary=outer\r\n" +
	"\r\n" +
	"--outer\r\n" +
	"Content-Type: multipart/alternative; boundary=inner\r\n" +
	"\r\n" +
	"--inner\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n" +
	"\r\n" +
	"Hello <Zoe>\r\n" +
	"--inner\r\n" +
	"Content-Type: text/html; charset=utf-8\r\n" +
	"\r\n" +
	"<script>alert(1)</script><form action=\"/_tenon/mail/clear\" method=\"post\"></form><p>Hello</p>\r\n" +
	"--inner--\r\n" +
	"--outer\r\n" +
	"Content-Type: application/pdf\r\n" +
	"Content-Disposition: attachment; filename=\"bill.pdf\"\r\n" +
	"\r\n" +
	"%PDF\r\n" +
	"--outer--\r\n"

func mailUI(t *testing.T, app *fakeApp) *UI {
	t.Helper()
	if app == nil {
		app = &fakeApp{bodies: map[string]string{"routes": routesJSON, "config": configJSON}}
	}
	u := newUI(t, app)
	u.AddMail(devmail.Parse("shop@example.com", []string{"zoe@example.com", "hidden@example.com"}, []byte(rawMail)))
	return u
}

func TestMailInboxPage(t *testing.T) {
	u := mailUI(t, nil)
	body := text(t, do(u, "GET", "/_tenon/mail", nil))
	for _, want := range []string{"Welcome, Zoe", "shop@example.com", "zoe@example.com, hidden@example.com", `href="/_tenon/mail/msg/m1"`, `href="/_tenon/mail" aria-current="page"`} {
		if !strings.Contains(body, want) {
			t.Errorf("inbox lacks %q:\n%s", want, body)
		}
	}
	if body := text(t, do(u, "GET", "/_tenon/", nil)); !strings.Contains(body, "Welcome, Zoe") || !strings.Contains(body, `href="/_tenon/mail"`) {
		t.Errorf("overview has no e-mail card:\n%s", body)
	}
	if body := text(t, do(newUI(t, nil), "GET", "/_tenon/routes", nil)); strings.Contains(body, `href="/_tenon/mail"`) {
		t.Error("Mail in the nav without mail")
	}
}

func TestMessagePage(t *testing.T) {
	u := mailUI(t, nil)
	body := text(t, do(u, "GET", "/_tenon/mail/msg/m1", nil))
	for _, want := range []string{`<iframe sandbox src="/_tenon/mail/msg/m1/html"`, `width="600"`, "<pre>Hello &lt;Zoe&gt;</pre>", "Content-Type",
		`href="/_tenon/mail/msg/m1/att/0"`, "bill.pdf", `href="/_tenon/mail/msg/m1?w=phone"`} {
		if !strings.Contains(body, want) {
			t.Errorf("message lacks %q:\n%s", want, body)
		}
	}
	if body := text(t, do(u, "GET", "/_tenon/mail/msg/m1?w=phone", nil)); !strings.Contains(body, `width="375"`) {
		t.Error("phone width")
	}
	if res := do(u, "GET", "/_tenon/mail/msg/m9", nil); res.StatusCode != 404 {
		t.Errorf("unknown message = %d", res.StatusCode)
	}
}

func TestMessageHTMLIsSandboxed(t *testing.T) {
	u := mailUI(t, nil)
	res := do(u, "GET", "/_tenon/mail/msg/m1/html", nil)
	csp := res.Header.Get("Content-Security-Policy")
	if !strings.HasPrefix(csp, "sandbox;") || !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "frame-ancestors 'self'") || strings.Contains(csp, "script-src") {
		t.Errorf("CSP %q", csp)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		t.Errorf("headers %v", res.Header)
	}
	if !strings.Contains(text(t, res), "<p>Hello</p>") {
		t.Error("HTML not served")
	}
	page := text(t, do(u, "GET", "/_tenon/mail/msg/m1", nil))
	if strings.Contains(page, "allow-") {
		t.Error("the iframe sandbox allows something")
	}
}

func TestAttachmentDownload(t *testing.T) {
	u := mailUI(t, nil)
	res := do(u, "GET", "/_tenon/mail/msg/m1/att/0", nil)
	if res.Header.Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") ||
		!strings.Contains(res.Header.Get("Content-Disposition"), "bill.pdf") || text(t, res) != "%PDF" {
		t.Errorf("attachment %v", res.Header)
	}
	for _, p := range []string{"/_tenon/mail/msg/m1/att/1", "/_tenon/mail/msg/m1/att/x", "/_tenon/mail/msg/m9/att/0"} {
		if res := do(u, "GET", p, nil); res.StatusCode != 404 {
			t.Errorf("%s = %d", p, res.StatusCode)
		}
	}
}

func TestClearMail(t *testing.T) {
	u := mailUI(t, nil)
	if res := do(u, "POST", "/_tenon/mail/clear", url.Values{}); res.StatusCode != 403 {
		t.Errorf("without token = %d", res.StatusCode)
	}
	res := do(u, "POST", "/_tenon/mail/clear", url.Values{"token": {u.token}}, "Sec-Fetch-Site", "same-origin")
	if res.StatusCode != 303 || res.Header.Get("Location") != "/_tenon/mail" {
		t.Errorf("clear = %d %s", res.StatusCode, res.Header.Get("Location"))
	}
	if body := text(t, do(u, "GET", "/_tenon/mail", nil)); strings.Contains(body, "Welcome, Zoe") {
		t.Error("not cleared")
	}
}

func TestBrokenMessage(t *testing.T) {
	u := newUI(t, nil)
	u.AddMail(devmail.Parse("a@x.test", nil, []byte("not <b>a</b> message")))
	body := text(t, do(u, "GET", "/_tenon/mail/msg/m1", nil))
	if !strings.Contains(body, "not a message") || !strings.Contains(body, "not &lt;b&gt;a&lt;/b&gt; message") {
		t.Errorf("broken message:\n%s", body)
	}
}

func TestPreviewPages(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{
		"routes": routesJSON, "config": configJSON,
		"mail/preview":         `[{"name":"welcome"},{"name":"broken"}]`,
		"mail/preview/welcome": `{"name":"welcome","subject":"Welcome, Zoë","html":"<p>Hi</p>","text":"Hi"}`,
		"mail/preview/broken":  `{"name":"broken","subject":"","html":"","text":"","error":"broken.sample.json: <bad>"}`,
	}}
	u := newUI(t, app)
	body := text(t, do(u, "GET", "/_tenon/mail", nil))
	if !strings.Contains(body, `href="/_tenon/mail/preview/welcome"`) || !strings.Contains(body, `href="/_tenon/mail" aria-current="page"`) {
		t.Errorf("inbox lacks previews:\n%s", body)
	}
	body = text(t, do(u, "GET", "/_tenon/mail/preview/welcome", nil))
	if !strings.Contains(body, "Welcome, Zoë") || !strings.Contains(body, `<iframe sandbox src="/_tenon/mail/preview/welcome/html"`) {
		t.Errorf("preview page:\n%s", body)
	}
	res := do(u, "GET", "/_tenon/mail/preview/welcome/html", nil)
	if !strings.HasPrefix(res.Header.Get("Content-Security-Policy"), "sandbox;") || text(t, res) != "<p>Hi</p>" {
		t.Errorf("preview html %v", res.Header)
	}
	if body := text(t, do(u, "GET", "/_tenon/mail/preview/broken", nil)); !strings.Contains(body, "broken.sample.json: &lt;bad&gt;") {
		t.Errorf("preview error:\n%s", body)
	}
}
