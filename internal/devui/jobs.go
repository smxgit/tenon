package devui

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// JobsChanged tells the open Jobs pages that the application's jobs
// changed; other pages do not reload.
func (u *UI) JobsChanged() { u.send("jobs") }

// jobsShown reports whether the nav shows Jobs: the jobs module is
// installed.
func (u *UI) jobsShown() bool {
	installed, _ := u.installed()
	return slices.Contains(installed, "jobs")
}

// job is a job, as the dev API gives it.
type job struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Queue       string    `json:"queue"`
	State       string    `json:"state"`
	Attempt     int       `json:"attempt"`
	MaxAttempts int       `json:"max_attempts"`
	RunAt       time.Time `json:"run_at"`
	CreatedAt   time.Time `json:"created_at"`
	FinishedAt  time.Time `json:"finished_at"`
	LastError   string    `json:"last_error"`
	Args        string    `json:"args"`
}

// ErrorLine is the first line of the last error, cut for the table.
func (j job) ErrorLine() string {
	line, _, _ := strings.Cut(j.LastError, "\n")
	if r := []rune(line); len(r) > 120 {
		return string(r[:120]) + "…"
	}
	return line
}

// PrettyArgs is the arguments indented, or as they are if not JSON.
func (j job) PrettyArgs() string {
	v := jsontext.Value(j.Args)
	if err := v.Indent(jsontext.WithIndent("  ")); err != nil {
		return j.Args
	}
	return string(v)
}

type schedule struct {
	Name     string    `json:"name"`
	Spec     string    `json:"spec"`
	Timezone string    `json:"timezone"`
	Next     time.Time `json:"next"`
	Last     time.Time `json:"last"`
}

// stateOrder is the order of the states in the counts.
var stateOrder = []string{"queued", "running", "done", "failed", "cancelled"}

// queueCount is the counts of a queue, in stateOrder.
type queueCount struct {
	Queue  string
	States []stateCount
}

type stateCount struct {
	State string
	N     int
}

type jobsData struct {
	Counts       []queueCount
	Jobs         []job
	Schedules    []schedule
	State, Queue string // the filter
	Notice       string
}

// jobsPath is the dev API path of the list, with its filter.
func jobsPath(state, queue string) string {
	q := url.Values{}
	if state != "" {
		q.Set("state", state)
	}
	if queue != "" {
		q.Set("queue", queue)
	}
	if len(q) == 0 {
		return "jobs"
	}
	return "jobs?" + q.Encode()
}

// States are the states the list filters on.
func (jobsData) States() []string { return stateOrder }

// FilterURL is the page filtered by state and queue.
func (jobsData) FilterURL(state, queue string) string {
	return "/_tenon/" + jobsPath(state, queue)
}

func (u *UI) jobsView(r *http.Request) *view {
	v := u.view("jobs", "Jobs")
	q := r.URL.Query()
	d := jobsData{State: q.Get("state"), Queue: q.Get("queue")}
	switch done := q.Get("done"); {
	case done == "enqueued":
		d.Notice = "The schedule's job is queued."
	case strings.HasPrefix(done, "deleted-"):
		d.Notice = "Deleted " + strings.TrimPrefix(done, "deleted-") + " finished jobs."
	}
	var list struct {
		Stats map[string]map[string]int `json:"stats"`
		Jobs  []job                     `json:"jobs"`
	}
	if v.use(u.cache.get(r.Context(), jobsPath(d.State, d.Queue)), &list) {
		d.Jobs = list.Jobs
		for queue, m := range list.Stats {
			qc := queueCount{Queue: queue}
			for _, s := range stateOrder {
				if m[s] > 0 {
					qc.States = append(qc.States, stateCount{s, m[s]})
				}
			}
			d.Counts = append(d.Counts, qc)
		}
		slices.SortFunc(d.Counts, func(a, b queueCount) int { return cmp.Compare(a.Queue, b.Queue) })
	}
	if !v.Down && v.Problem == "" {
		var sv view // the list's view already says how fresh the data is
		sv.use(u.cache.get(r.Context(), "jobs/schedules"), &d.Schedules)
	}
	if p := problemOf(r); p != "" {
		v.Problem = p
	}
	v.Data = d
	return v
}

func (u *UI) jobsPage(w http.ResponseWriter, r *http.Request) {
	u.render(w, "jobs", u.jobsView(r))
}

type jobData struct {
	Job    job
	Notice string
}

// jobView is the detail of job id; found is false when the application
// has no such job.
func (u *UI) jobView(r *http.Request) (v *view, found bool) {
	id := r.PathValue("id")
	v = u.view("jobs", "Job "+id)
	if _, err := strconv.ParseInt(id, 10, 64); err != nil {
		return v, false
	}
	f := u.cache.get(r.Context(), "jobs/"+id)
	if se, ok := errors.AsType[*StatusError](f.Err); ok && se.Code == http.StatusNotFound && strings.Contains(se.Body, `"not found"`) {
		return v, false
	}
	d := jobData{}
	switch r.URL.Query().Get("done") {
	case "retried":
		d.Notice = "The job is queued again, from its first attempt."
	case "cancelled":
		d.Notice = "The job is cancelled."
	}
	if v.use(f, &d.Job) {
		v.Title = d.Job.Name + " #" + id
	}
	if p := problemOf(r); p != "" {
		v.Problem = p
	}
	v.Data = d
	return v, true
}

func (u *UI) jobPage(w http.ResponseWriter, r *http.Request) {
	v, found := u.jobView(r)
	if !found {
		http.Error(w, "no such job", http.StatusNotFound)
		return
	}
	u.render(w, "job", v)
}

// actionError is what the dev API said of a refused action.
func actionError(what string, err error) string {
	msg := err.Error()
	if se, ok := errors.AsType[*StatusError](err); ok {
		var body struct {
			Error string `json:"error"`
		}
		msg = strings.TrimSpace(se.Body)
		if json.Unmarshal([]byte(se.Body), &body) == nil && body.Error != "" {
			msg = body.Error
		}
	}
	return what + " failed: " + msg
}

// jobAction posts verb on job id, then shows the job.
func (u *UI) jobAction(verb, done, what string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if _, err := strconv.ParseInt(id, 10, 64); err != nil {
			http.Error(w, "bad job id", http.StatusBadRequest)
			return
		}
		if _, err := u.o.App.Post(r.Context(), "jobs/"+id+"/"+verb); err != nil {
			refused(w, r, "/_tenon/jobs/"+id, actionError(what, err))
			return
		}
		http.Redirect(w, r, "/_tenon/jobs/"+id+"?done="+done, http.StatusSeeOther)
	}
}

func (u *UI) runSchedule(w http.ResponseWriter, r *http.Request) {
	if _, err := u.o.App.Post(r.Context(), "jobs/schedules/"+url.PathEscape(r.PathValue("name"))+"/run"); err != nil {
		refused(w, r, "/_tenon/jobs", actionError("Run now", err))
		return
	}
	http.Redirect(w, r, "/_tenon/jobs?done=enqueued", http.StatusSeeOther)
}

func (u *UI) deleteFinished(w http.ResponseWriter, r *http.Request) {
	b, err := u.o.App.Post(r.Context(), "jobs/delete-finished")
	var out struct {
		Deleted int `json:"deleted"`
	}
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	if err != nil {
		refused(w, r, "/_tenon/jobs", actionError("Deleting finished jobs", err))
		return
	}
	http.Redirect(w, r, "/_tenon/jobs?done=deleted-"+strconv.Itoa(out.Deleted), http.StatusSeeOther)
}

// refused redirects to page with the reason an action failed: the result
// of a POST is never a page that a live reload would post again.
func refused(w http.ResponseWriter, r *http.Request, page, problem string) {
	http.Redirect(w, r, page+"?problem="+url.QueryEscape(problem), http.StatusSeeOther)
}

// problemOf is the reason a refused action gave, from the URL.
func problemOf(r *http.Request) string {
	if p := r.URL.Query().Get("problem"); p != "" {
		if r := []rune(p); len(r) > 500 {
			p = string(r[:500]) + "…"
		}
		return p
	}
	return ""
}
