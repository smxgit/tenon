package devui

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"time"
)

// pageNames are the pages, each templates/<name>.html in the layout.
var pageNames = []string{"overview", "routes", "config", "database", "modules", "module", "audit"}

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
	Build   *BuildState
	Token   string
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
	return &view{Title: title, Nav: nav, Name: u.o.Name, Profile: u.o.Profile, Build: u.buildState(), Token: u.token}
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
		var se *StatusError
		if !errors.As(f.Err, &se) {
			pv.Problem = f.Err.Error()
		}
		return false
	}
	if err := json.Unmarshal(f.Body, v); err != nil {
		pv.Problem = "the dev API answered something unexpected: " + err.Error()
		return false
	}
	return true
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
	type overview struct{ Routes, Keys int }
	okR := v.use(u.cache.get(r.Context(), "routes"), &routes)
	okC := v.use(u.cache.get(r.Context(), "config"), &entries)
	if okR || okC {
		v.Data = overview{len(routes), len(entries)}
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
