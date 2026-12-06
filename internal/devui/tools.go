package devui

import (
	"encoding/json/v2"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/smxgit/tenon/internal/catalog"
)

// Migration is a migration, as the dev API lists it.
type Migration struct {
	Version   int64  `json:"version"`
	Name      string `json:"name"`
	File      string `json:"file"`
	Applied   bool   `json:"applied"`
	AppliedAt string `json:"applied_at"`
}

type databaseData struct {
	NoDatabase bool
	Migrations []Migration
	Pending    int
	Applied    int // from ?applied=N after a run
}

func (u *UI) databasePage(w http.ResponseWriter, r *http.Request) {
	v := u.database(r)
	if n, err := strconv.Atoi(r.URL.Query().Get("applied")); err == nil {
		v.Data.(*databaseData).Applied = n
	}
	u.render(w, "database", v)
}

func (u *UI) database(r *http.Request) *view {
	v := u.view("database", "Database")
	d := &databaseData{}
	f := u.cache.get(r.Context(), "migrations")
	if se, ok := errors.AsType[*StatusError](f.Err); ok && se.Code == http.StatusNotFound {
		d.NoDatabase = true
	} else if v.use(f, &d.Migrations) {
		for _, m := range d.Migrations {
			if !m.Applied {
				d.Pending++
			}
		}
	}
	v.Data = d
	return v
}

// migrate applies the pending migrations, then shows the page again.
func (u *UI) migrate(w http.ResponseWriter, r *http.Request) {
	b, err := u.o.App.Post(r.Context(), "migrations/up")
	var out struct {
		Applied []string `json:"applied"`
	}
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		v := u.database(r)
		v.Problem = "Applying the migrations failed: " + err.Error()
		if se, ok := errors.AsType[*StatusError](err); ok {
			v.Problem = "Applying the migrations failed: " + se.Body
		}
		u.render(w, "database", v)
		return
	}
	http.Redirect(w, r, "/_tenon/database?applied="+strconv.Itoa(len(out.Applied)), http.StatusSeeOther)
}

type modulesData struct {
	Installed []catalog.Entry
	All       []catalog.Entry
	Note      string
}

func (u *UI) modulesPage(w http.ResponseWriter, r *http.Request) {
	v := u.view("modules", "Modules")
	d := modulesData{All: catalog.All()}
	installed, err := u.installed()
	if err != nil {
		d.Note = "Cannot read the project to tell installed modules: " + err.Error()
	}
	for _, e := range d.All {
		if slices.Contains(installed, e.Name) {
			d.Installed = append(d.Installed, e)
		}
	}
	v.Data = d
	u.render(w, "modules", v)
}

func (u *UI) installed() ([]string, error) {
	if u.o.Dir == "" {
		return nil, errors.New("no project directory")
	}
	pkg := u.o.Pkg
	if pkg == "" {
		pkg = "."
	}
	p, err := catalog.ReadProject(u.o.Dir, pkg)
	if err != nil {
		return nil, err
	}
	return catalog.Installed(p, pkg)
}

// keyRow is a key of a module with its value in the running application.
type keyRow struct {
	catalog.Key
	Set    bool
	Value  string
	Origin string
}

type moduleData struct {
	Entry     catalog.Entry
	Installed bool
	Keys      []keyRow
	YAML      string
}

func (u *UI) modulePage(w http.ResponseWriter, r *http.Request) {
	e, ok := catalog.Lookup(r.PathValue("name"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := u.view("modules", e.Name)
	installed, _ := u.installed()
	d := moduleData{Entry: e, Installed: slices.Contains(installed, e.Name), YAML: e.YAML()}
	var entries []Entry
	values := map[string]Entry{}
	if v.use(u.cache.get(r.Context(), "config"), &entries) {
		for _, c := range entries {
			values[c.Key] = c
		}
	}
	for _, k := range e.Keys {
		row := keyRow{Key: k}
		if c, ok := values[k.Path]; ok {
			row.Set, row.Value, row.Origin = true, c.Value, c.Origin
			if c.Secret || k.Secret {
				row.Value = "******"
			}
		}
		d.Keys = append(d.Keys, row)
	}
	v.Data = d
	u.render(w, "module", v)
}

type auditData struct {
	Available bool
	auditRun
}

func (u *UI) auditPage(w http.ResponseWriter, r *http.Request) {
	v := u.view("audit", "Audit")
	u.auditMu.Lock()
	v.Data = auditData{Available: u.o.Audit != nil, auditRun: u.audit}
	u.auditMu.Unlock()
	u.render(w, "audit", v)
}

// runAudit runs the audit, one at a time, then shows its report.
func (u *UI) runAudit(w http.ResponseWriter, r *http.Request) {
	if u.o.Audit == nil {
		http.NotFound(w, r)
		return
	}
	u.auditMu.Lock()
	if u.audit.Running {
		u.auditMu.Unlock()
		http.Error(w, "the audit is already running", http.StatusConflict)
		return
	}
	u.audit.Running = true
	u.auditMu.Unlock()
	report, err := u.o.Audit(r.Context())
	run := auditRun{Report: report, At: time.Now()}
	if err != nil {
		run.Err = err.Error()
	}
	u.auditMu.Lock()
	u.audit = run
	u.auditMu.Unlock()
	http.Redirect(w, r, "/_tenon/audit", http.StatusSeeOther)
}
