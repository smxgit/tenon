package devui

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/devmail"
)

// pageNames are the pages, each templates/<name>.html in the layout.
var pageNames = []string{"overview", "routes", "config", "database", "modules", "module", "audit", "tests", "cover", "mail", "message", "preview", "jobs", "job"}

func parsePages() map[string]*template.Template {
	funcs := template.FuncMap{"badge": badge}
	layout := template.Must(template.New("layout.html").Funcs(funcs).ParseFS(files, "templates/layout.html"))
	pages := make(map[string]*template.Template)
	for _, name := range pageNames {
		pages[name] = template.Must(template.Must(layout.Clone()).ParseFS(files, "templates/"+name+".html"))
	}
	return pages
}

// badge is the build state in the top bar.
func badge(b *BuildState) string {
	switch {
	case b == nil:
		return "Building…"
	case b.OK:
		return fmt.Sprintf("Build ok · %.1f s", b.Took.Seconds())
	default:
		return b.Title
	}
}

func (u *UI) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_tenon", u.overview)
	mux.HandleFunc("GET /_tenon/{$}", u.overview)
	mux.HandleFunc("GET /_tenon/routes", u.routesPage)
	mux.HandleFunc("GET /_tenon/config", u.configPage)
	mux.HandleFunc("GET /_tenon/database", u.databasePage)
	mux.HandleFunc("POST /_tenon/database/migrate", u.migrate)
	mux.HandleFunc("GET /_tenon/tests", u.testsPage)
	mux.HandleFunc("POST /_tenon/tests/run", u.runAll)
	mux.HandleFunc("GET /_tenon/tests/cover", u.coverPage)
	mux.HandleFunc("GET /_tenon/mail", u.mailPage)
	mux.HandleFunc("POST /_tenon/mail/clear", u.clearMail)
	mux.HandleFunc("GET /_tenon/mail/preview/{name}", u.previewPage)
	mux.HandleFunc("GET /_tenon/mail/preview/{name}/html", u.previewHTML)
	mux.HandleFunc("GET /_tenon/mail/msg/{id}", u.messagePage)
	mux.HandleFunc("GET /_tenon/mail/msg/{id}/html", u.messageHTML)
	mux.HandleFunc("GET /_tenon/mail/msg/{id}/att/{n}", u.attachment)
	mux.HandleFunc("GET /_tenon/jobs", u.jobsPage)
	mux.HandleFunc("GET /_tenon/jobs/{id}", u.jobPage)
	mux.HandleFunc("POST /_tenon/jobs/{id}/retry", u.jobAction("retry", "retried", "Retry"))
	mux.HandleFunc("POST /_tenon/jobs/{id}/cancel", u.jobAction("cancel", "cancelled", "Cancel"))
	mux.HandleFunc("POST /_tenon/jobs/schedules/{name}/run", u.runSchedule)
	mux.HandleFunc("POST /_tenon/jobs/delete-finished", u.deleteFinished)
	mux.HandleFunc("GET /_tenon/modules", u.modulesPage)
	mux.HandleFunc("GET /_tenon/modules/{name}", u.modulePage)
	mux.HandleFunc("GET /_tenon/audit", u.auditPage)
	mux.HandleFunc("POST /_tenon/audit", u.runAudit)
	mux.HandleFunc("GET /_tenon/ui/events", u.events)
	mux.HandleFunc("GET /_tenon/ui/app.css", static("app.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /_tenon/ui/live.js", static("live.js", "text/javascript; charset=utf-8"))
	return mux
}

// view is what every page template gets.
type view struct {
	Title   string
	Nav     string
	Name    string
	Profile string
	Addr    string // where the proxy answers, localhost:port
	Build   *BuildState
	// TestsBadge and TestsClass are the tests badge, "" for none.
	TestsBadge, TestsClass string
	Token                  string
	// Mail and Jobs show their entries in the nav.
	Mail, Jobs bool
	// Stale is set when the application did not answer and the page shows
	// older data, from StaleAt; Down when there is nothing to show.
	Stale   bool
	StaleAt string
	Down    bool
	// Problem is an error of the dev API itself.
	Problem string
	Data    any
}

func (u *UI) view(nav, title string) *view {
	badge, class := u.testBadge()
	return &view{Mail: nav == "mail" || u.mailShown(), Jobs: nav == "jobs" || u.jobsShown(), TestsBadge: badge, TestsClass: class, Title: title, Nav: nav, Name: u.o.Name, Profile: u.o.Profile, Addr: "localhost:" + u.port, Build: u.buildState(), Token: u.token}
}

// use decodes f into v and records on the view how fresh it is. It
// reports whether v holds data.
func (pv *view) use(f fetched, v any) bool {
	if f.Stale {
		if f.Body == nil {
			pv.Down = true
			return false
		}
		pv.Stale, pv.StaleAt = true, f.At.Format(time.TimeOnly)
	}
	if f.Err != nil {
		pv.Problem = describe(f.Err)
		return false
	}
	if err := json.Unmarshal(f.Body, v); err != nil {
		pv.Problem = "the dev API answered something unexpected: " + err.Error()
		return false
	}
	return true
}

// describe says what went wrong when reading the dev API.
func describe(err error) string {
	se, ok := errors.AsType[*StatusError](err)
	switch {
	case !ok:
		return err.Error()
	case se.Code == http.StatusNotFound && strings.Contains(se.Body, `"no jobs"`):
		return "The application installs no jobs module: add it with tenon add jobs."
	case se.Code == http.StatusNotFound && !isNoDatabase(se):
		return "The application has no dev API: its version of Tenon is older than this tenon command. Update github.com/smxgit/tenon in go.mod."
	default:
		return fmt.Sprintf("The application answered %d: %s", se.Code, strings.TrimSpace(se.Body))
	}
}

// isNoDatabase reports the dev API's answer for an application without
// database.
func isNoDatabase(se *StatusError) bool {
	return se.Code == http.StatusNotFound && strings.Contains(se.Body, `"no database"`)
}

func (u *UI) render(w http.ResponseWriter, page string, v *view) {
	var buf bytes.Buffer
	if err := u.pages[page].ExecuteTemplate(&buf, "layout.html", v); err != nil {
		http.Error(w, "devui: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(buf.Bytes())
}

// Route is a route of the application, as the dev API lists it.
type Route struct {
	Method  string `json:"method"`
	Pattern string `json:"pattern"`
	Access  string `json:"access"`
	Input   string `json:"input"`
	Output  string `json:"output"`
	HTML    bool   `json:"html"`
}

// Entry is a resolved configuration key, as the dev API lists it.
type Entry struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	Origin string `json:"origin"`
	Secret bool   `json:"secret"`
}

func (u *UI) overview(w http.ResponseWriter, r *http.Request) {
	v := u.view("overview", "Overview")
	var routes []Route
	var entries []Entry
	type overview struct {
		Routes, Keys, Pending int
		NoDatabase            bool
		Modules               []string
		Tests                 string // summary, "" when unknown or off
		Mail                  []devmail.Message
		MailShown             bool
	}
	okR := v.use(u.cache.get(r.Context(), "routes"), &routes)
	okC := v.use(u.cache.get(r.Context(), "config"), &entries)
	if okR || okC {
		o := overview{Routes: len(routes), Keys: len(entries)}
		_, o.Pending, o.NoDatabase = u.migrations(r, v)
		o.Modules, _ = u.installed()
		if res, s := u.merged(); !s.Off && len(res.Packages) > 0 {
			o.Tests = res.Summary()
		}
		o.Mail, o.MailShown = u.inbox.List(), v.Mail
		o.Mail = o.Mail[:min(len(o.Mail), 3)]
		v.Data = o
	}
	u.render(w, "overview", v)
}

func (u *UI) routesPage(w http.ResponseWriter, r *http.Request) {
	v := u.view("routes", "Routes")
	var routes []Route
	if v.use(u.cache.get(r.Context(), "routes"), &routes) {
		v.Data = routes
	}
	u.render(w, "routes", v)
}

func (u *UI) configPage(w http.ResponseWriter, r *http.Request) {
	v := u.view("config", "Configuration")
	var entries []Entry
	if v.use(u.cache.get(r.Context(), "config"), &entries) {
		for i := range entries {
			if entries[i].Secret {
				entries[i].Value = "******"
			}
		}
		v.Data = entries
	}
	u.render(w, "config", v)
}
