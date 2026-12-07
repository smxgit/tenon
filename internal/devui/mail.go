package devui

import (
	"context"
	"encoding/json/v2"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/smxgit/tenon/internal/devmail"
)

// mailCSP is the policy of captured and previewed HTML: untrusted, it runs
// in a sandbox with no script, no form, no request but images and fonts,
// and only this page may frame it.
const mailCSP = "sandbox; default-src 'none'; img-src data: https: http:; style-src 'unsafe-inline'; font-src data: https:; frame-ancestors 'self'"

// AddMail keeps a captured e-mail and tells open pages.
func (u *UI) AddMail(m devmail.Message) {
	u.inbox.Add(m)
	u.notify()
}

// mailShown reports whether the nav shows Mail: the mail module is
// installed, or e-mail was captured.
func (u *UI) mailShown() bool {
	if len(u.inbox.List()) > 0 {
		return true
	}
	installed, _ := u.installed()
	return slices.Contains(installed, "mail")
}

// previewName is a template the application previews.
type previewName struct {
	Name string `json:"name"`
}

// preview is a template rendered with its sample data.
type preview struct {
	Name    string `json:"name"`
	Subject string `json:"subject"`
	HTML    string `json:"html"`
	Text    string `json:"text"`
	Error   string `json:"error"`
}

// previews lists the application's templates, nil when it has none or
// does not answer.
func (u *UI) previews(ctx context.Context) []previewName {
	if u.o.App == nil {
		return nil
	}
	f := u.cache.get(ctx, "mail/preview")
	var out []previewName
	if f.Err != nil || json.Unmarshal(f.Body, &out) != nil {
		return nil
	}
	return out
}

func (u *UI) fetchPreview(ctx context.Context, name string) (preview, fetched, bool) {
	if u.o.App == nil {
		return preview{}, fetched{Err: &StatusError{Code: http.StatusNotFound}}, false
	}
	f := u.cache.get(ctx, "mail/preview/"+url.PathEscape(name))
	var p preview
	if f.Err != nil || json.Unmarshal(f.Body, &p) != nil {
		return preview{}, f, false
	}
	return p, f, true
}

func (u *UI) mailPage(w http.ResponseWriter, r *http.Request) {
	v := u.view("mail", "Mail")
	v.Data = struct {
		Messages []devmail.Message
		Previews []previewName
	}{u.inbox.List(), u.previews(r.Context())}
	u.render(w, "mail", v)
}

// width is the iframe width of ?w=: desktop or phone.
func width(r *http.Request) (int, bool) {
	if r.URL.Query().Get("w") == "phone" {
		return 375, true
	}
	return 600, false
}

func (u *UI) messagePage(w http.ResponseWriter, r *http.Request) {
	m, ok := u.inbox.Get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := u.view("mail", cmpOr(m.Subject, "(no subject)"))
	wd, phone := width(r)
	v.Data = struct {
		Msg   devmail.Message
		Width int
		Phone bool
		Raw   string
	}{m, wd, phone, string(m.Raw)}
	u.render(w, "message", v)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// writeMailHTML serves untrusted HTML for a sandboxed iframe.
func writeMailHTML(w http.ResponseWriter, html string) {
	h := w.Header()
	h.Set("Content-Security-Policy", mailCSP)
	h.Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(html))
}

func (u *UI) messageHTML(w http.ResponseWriter, r *http.Request) {
	m, ok := u.inbox.Get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeMailHTML(w, m.HTML)
}

func (u *UI) attachment(w http.ResponseWriter, r *http.Request) {
	m, ok := u.inbox.Get(r.PathValue("id"))
	n, err := strconv.Atoi(r.PathValue("n"))
	if !ok || err != nil || n < 0 || n >= len(m.Attachments) {
		http.NotFound(w, r)
		return
	}
	a := m.Attachments[n]
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": strings.ToValidUTF8(a.Name, "_")}))
	w.Write(a.Data)
}

func (u *UI) clearMail(w http.ResponseWriter, r *http.Request) {
	u.inbox.Clear()
	u.notify()
	http.Redirect(w, r, "/_tenon/mail", http.StatusSeeOther)
}

func (u *UI) previewPage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	v := u.view("mail", "Preview of "+name)
	p, f, ok := u.fetchPreview(r.Context(), name)
	if !ok {
		if se, isStatus := f.Err.(*StatusError); isStatus && se.Code == http.StatusNotFound {
			http.NotFound(w, r)
			return
		}
		v.Down = true
	}
	v.Stale = f.Stale && ok
	if v.Stale {
		v.StaleAt = f.At.Format("15:04:05")
	}
	wd, phone := width(r)
	v.Data = struct {
		P     preview
		Name  string
		Width int
		Phone bool
	}{p, name, wd, phone}
	u.render(w, "preview", v)
}

func (u *UI) previewHTML(w http.ResponseWriter, r *http.Request) {
	p, _, ok := u.fetchPreview(r.Context(), r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeMailHTML(w, p.HTML)
}
