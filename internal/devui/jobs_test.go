package devui

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/scaffold"
)

const (
	jobsJSON = `{"stats":{"mail":{"failed":1,"queued":2},"default":{"done":5}},"jobs":[` +
		`{"id":7,"name":"welcome","queue":"mail","state":"failed","attempt":3,"max_attempts":3,"run_at":"2027-01-02T03:04:05Z","created_at":"2027-01-02T03:04:00Z","finished_at":"2027-01-02T03:05:00Z","last_error":"smtp <script>alert(1)</script>\nsecond line"},` +
		`{"id":8,"name":"report","queue":"default","state":"queued","attempt":0,"max_attempts":10,"run_at":"2027-01-02T03:04:05Z","created_at":"2027-01-02T03:04:00Z","last_error":""}]}`
	schedulesJSON = `[{"name":"nightly","spec":"0 3 * * *","timezone":"Europe/Paris","next":"2027-01-03T02:00:00Z","last":"2027-01-02T02:00:00Z"}]`
	job7JSON      = `{"id":7,"name":"welcome","queue":"mail","state":"failed","attempt":3,"max_attempts":3,"run_at":"2027-01-02T03:04:05Z","created_at":"2027-01-02T03:04:00Z","finished_at":"2027-01-02T03:05:00Z","last_error":"smtp down\nat line 2","args":"{\"UserID\":\"<b>42</b>\"}"}`
	job8JSON      = `{"id":8,"name":"report","queue":"default","state":"queued","attempt":0,"max_attempts":10,"run_at":"2027-01-02T03:04:05Z","created_at":"2027-01-02T03:04:00Z","last_error":"","args":"not json"}`
)

func jobsApp() *fakeApp {
	return &fakeApp{bodies: map[string]string{
		"jobs": jobsJSON, "jobs?queue=mail&state=failed": jobsJSON, "jobs/schedules": schedulesJSON,
		"jobs/7": job7JSON, "jobs/8": job8JSON, "jobs/99": `!404 {"error":"not found"}`,
		"POST jobs/7/retry": `{"ok":true}`, "POST jobs/8/cancel": `{"ok":true}`,
		"POST jobs/schedules/nightly/run": `{"ok":true}`, "POST jobs/delete-finished": `{"deleted":6}`,
	}}
}

func TestJobsPage(t *testing.T) {
	app := jobsApp()
	u := newUI(t, app)
	body := text(t, do(u, "GET", "/_tenon/jobs", nil))
	for _, want := range []string{"welcome", "report", "/_tenon/jobs/7", "3/3", "mail", "nightly", "0 3 * * *", "Europe/Paris",
		"Delete finished jobs", "Run now", "/_tenon/jobs?queue=mail&amp;state=failed", "smtp &lt;script&gt;"} {
		if !strings.Contains(body, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "second line") {
		t.Error("the error is not escaped, or not cut to its first line")
	}
	body = text(t, do(u, "GET", "/_tenon/jobs?state=failed&queue=mail", nil))
	if !strings.Contains(body, "welcome") {
		t.Errorf("filtered page:\n%s", body)
	}
}

func TestJobsLongError(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	app := jobsApp()
	app.bodies["jobs"] = `{"stats":{},"jobs":[{"id":9,"name":"big","queue":"default","state":"failed","attempt":1,"max_attempts":1,"last_error":"` + long + `"}]}`
	body := text(t, do(newUI(t, app), "GET", "/_tenon/jobs", nil))
	if len(body) > 100<<10 || !strings.Contains(body, "…") {
		t.Errorf("a 1 MiB error is not cut: page of %d bytes", len(body))
	}
}

func TestJobPage(t *testing.T) {
	u := newUI(t, jobsApp())
	body := text(t, do(u, "GET", "/_tenon/jobs/7", nil))
	for _, want := range []string{"welcome", "&#34;UserID&#34;: &#34;&lt;b&gt;42&lt;/b&gt;&#34;", "smtp down\nat line 2", "Retry", "2027-01-02"} {
		if !strings.Contains(body, want) {
			t.Errorf("job 7 lacks %q", want)
		}
	}
	if strings.Contains(body, ">Cancel<") {
		t.Error("Cancel on a failed job")
	}
	body = text(t, do(u, "GET", "/_tenon/jobs/8", nil))
	if !strings.Contains(body, "not json") || !strings.Contains(body, ">Cancel<") || strings.Contains(body, ">Retry<") {
		t.Errorf("job 8:\n%s", body)
	}
	if res := do(u, "GET", "/_tenon/jobs/99", nil); res.StatusCode != 404 {
		t.Errorf("unknown job = %d", res.StatusCode)
	}
}

func TestJobActions(t *testing.T) {
	app := jobsApp()
	u := newUI(t, app)
	for _, c := range []struct{ path, api, loc string }{
		{"/_tenon/jobs/7/retry", "jobs/7/retry", "/_tenon/jobs/7?done=retried"},
		{"/_tenon/jobs/8/cancel", "jobs/8/cancel", "/_tenon/jobs/8?done=cancelled"},
		{"/_tenon/jobs/schedules/nightly/run", "jobs/schedules/nightly/run", "/_tenon/jobs?done=enqueued"},
		{"/_tenon/jobs/delete-finished", "jobs/delete-finished", "/_tenon/jobs?done=deleted-6"},
	} {
		code, loc := post(u, c.path, nil)
		if code != 303 || loc != c.loc || app.posted[len(app.posted)-1] != c.api {
			t.Errorf("%s = %d %s, posted %v", c.path, code, loc, app.posted)
		}
	}
	if body := text(t, do(u, "GET", "/_tenon/jobs?done=deleted-6", nil)); !strings.Contains(body, "Deleted 6 finished jobs") {
		t.Error("no notice after delete")
	}
	if body := text(t, do(u, "GET", "/_tenon/jobs/7?done=retried", nil)); !strings.Contains(body, "queued again") {
		t.Error("no notice after retry")
	}
	// A refused action redirects, so that a reload never posts again,
	// to the page that shows the reason.
	code, loc := post(u, "/_tenon/jobs/8/retry", nil)
	if code != 303 || !strings.HasPrefix(loc, "/_tenon/jobs/8?problem=") {
		t.Fatalf("refused retry = %d %s", code, loc)
	}
	if body := text(t, do(u, "GET", loc, nil)); !strings.Contains(body, "Retry failed: no database") {
		t.Errorf("refused retry page:\n%s", body)
	}
	code, loc = post(u, "/_tenon/jobs/schedules/nope/run", nil)
	if code != 303 || !strings.HasPrefix(loc, "/_tenon/jobs?problem=") {
		t.Errorf("refused run = %d %s", code, loc)
	}
	// Without the token: refused.
	if res := do(u, "POST", "/_tenon/jobs/7/retry", url.Values{}, "Sec-Fetch-Site", "same-origin"); res.StatusCode != 403 {
		t.Errorf("no token = %d", res.StatusCode)
	}
}

func TestJobsPageAppDown(t *testing.T) {
	app := jobsApp()
	u := newUI(t, app)
	do(u, "GET", "/_tenon/jobs", nil)
	app.setDown(true)
	body := text(t, do(u, "GET", "/_tenon/jobs", nil))
	if !strings.Contains(body, "showing data from") || !strings.Contains(body, "welcome") {
		t.Errorf("stale page:\n%s", body)
	}
	if code, loc := post(u, "/_tenon/jobs/7/retry", nil); code != 303 || !strings.Contains(loc, "problem=") {
		t.Errorf("retry while down = %d %s, want a redirect to the reason", code, loc)
	}
	if body := text(t, do(newUI(t, &fakeApp{down: true}), "GET", "/_tenon/jobs", nil)); !strings.Contains(body, "Application not reachable") {
		t.Error("no down banner")
	}
}

func TestJobsNav(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "notes")
	if _, err := scaffold.Write(scaffold.Options{Dir: dir, Module: "example.com/notes", TenonVersion: "v0.8.0", DB: "sqlite"}); err != nil {
		t.Fatal(err)
	}
	u := New(Options{Name: "notes", Addr: "localhost:8080", Dir: dir, Pkg: ".", App: jobsApp()})
	if body := text(t, do(u, "GET", "/_tenon/", nil)); strings.Contains(body, `href="/_tenon/jobs"`) {
		t.Error("Jobs in the nav without the module")
	}
	main := filepath.Join(dir, "main.go")
	b, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	src := strings.Replace(string(b), "db := a.Database(sqlite.Driver())", "db := a.Database(sqlite.Driver())\n\ta.Install(jobs.Module(db))", 1)
	src = strings.Replace(src, "import (", "import (\n\t\"github.com/smxgit/tenon/jobs\"", 1)
	if err := os.WriteFile(main, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if body := text(t, do(u, "GET", "/_tenon/", nil)); !strings.Contains(body, `href="/_tenon/jobs"`) {
		t.Error("no Jobs in the nav with the module")
	}
}

func TestJobsPageWithoutModule(t *testing.T) {
	app := &fakeApp{bodies: map[string]string{"jobs": `!404 {"error":"no jobs"}`}}
	body := text(t, do(newUI(t, app), "GET", "/_tenon/jobs", nil))
	if !strings.Contains(body, "tenon add jobs") || strings.Contains(body, "older than this tenon command") {
		t.Errorf("page:\n%s", body)
	}
}

// Only the Jobs pages reload on job events; every page reloads on builds.
func TestJobsLiveOnlyOnJobsPages(t *testing.T) {
	u := newUI(t, jobsApp())
	if body := text(t, do(u, "GET", "/_tenon/jobs", nil)); !strings.Contains(body, `data-live="jobs"`) {
		t.Error("the Jobs page does not listen to job events")
	}
	if body := text(t, do(u, "GET", "/_tenon/jobs/7", nil)); !strings.Contains(body, `data-live="jobs"`) {
		t.Error("the job page does not listen to job events")
	}
	if body := text(t, do(u, "GET", "/_tenon/routes", nil)); strings.Contains(body, `data-live="jobs"`) {
		t.Error("the Routes page reloads on job events")
	}
	js := text(t, do(u, "GET", "/_tenon/ui/live.js", nil))
	if !strings.Contains(js, `addEventListener("jobs"`) || !strings.Contains(js, "dataset.live") {
		t.Errorf("live.js does not handle job events:\n%s", js)
	}
}
