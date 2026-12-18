//go:build tenondev

package devmode

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/devhook"
)

var at = time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)

func fakeJobs(log *[]string) devhook.JobsSource {
	job := devhook.Job{ID: 7, Name: "welcome", Queue: "mail", State: "failed", Attempt: 3, MaxAttempts: 3,
		RunAt: at, CreatedAt: at, FinishedAt: at, Args: []byte(`{"UserID":"42"}`), LastError: "smtp: <down>"}
	return devhook.JobsSource{
		List: func(_ context.Context, state, queue string) ([]devhook.Job, error) {
			*log = append(*log, "list "+state+" "+queue)
			return []devhook.Job{job}, nil
		},
		Get: func(_ context.Context, id int64) (devhook.Job, error) {
			if id != 7 {
				return devhook.Job{}, devhook.ErrNotFound
			}
			return job, nil
		},
		Stats: func(context.Context) (map[string]map[string]int, error) {
			return map[string]map[string]int{"mail": {"failed": 1}}, nil
		},
		Schedules: func(context.Context) ([]devhook.Schedule, error) {
			return []devhook.Schedule{{Name: "nightly", Spec: "0 3 * * *", Timezone: "Europe/Paris", Next: at}}, nil
		},
		Retry: func(_ context.Context, id int64) error {
			*log = append(*log, fmt.Sprint("retry ", id))
			if id == 8 {
				return fmt.Errorf("%w: job 8 is done, not failed", devhook.ErrConflict)
			}
			return nil
		},
		Cancel: func(_ context.Context, id int64) error { *log = append(*log, fmt.Sprint("cancel ", id)); return nil },
		RunSchedule: func(_ context.Context, name string) error {
			if name != "nightly" {
				return devhook.ErrNotFound
			}
			*log = append(*log, "run "+name)
			return nil
		},
		DeleteFinished: func(context.Context) (int, error) { return 4, nil },
	}
}

func TestJobsAPI(t *testing.T) {
	var log []string
	h := API(Source{Routes: fixed(`[]`), Config: fixed(`[]`), Jobs: fakeJobs(&log)})
	for _, c := range []struct {
		method, path string
		code         int
		want         []string
	}{
		{"GET", "/_tenon/api/jobs?state=failed&queue=mail", 200, []string{`"stats":{"mail":{"failed":1}}`, `"id":7`, `"name":"welcome"`, `"max_attempts":3`, `"run_at":"2027-01-02T03:04:05Z"`, `"last_error":"smtp: <down>"`}},
		{"GET", "/_tenon/api/jobs/7", 200, []string{`"args":"{\"UserID\":\"42\"}"`, `"finished_at":"2027-01-02T03:04:05Z"`}},
		{"GET", "/_tenon/api/jobs/9", 404, nil},
		{"GET", "/_tenon/api/jobs/x", 400, nil},
		{"GET", "/_tenon/api/jobs/schedules", 200, []string{`"name":"nightly"`, `"timezone":"Europe/Paris"`, `"next":"2027-01-02T03:04:05Z"`}},
		{"POST", "/_tenon/api/jobs/7/retry", 200, nil},
		{"POST", "/_tenon/api/jobs/8/retry", 409, []string{"job 8 is done, not failed"}},
		{"POST", "/_tenon/api/jobs/7/cancel", 200, nil},
		{"POST", "/_tenon/api/jobs/schedules/nightly/run", 200, nil},
		{"POST", "/_tenon/api/jobs/schedules/nope/run", 404, nil},
		{"POST", "/_tenon/api/jobs/delete-finished", 200, []string{`{"deleted":4}`}},
		{"GET", "/_tenon/api/jobs/7/retry", 405, nil},
	} {
		res, body := serve(t, h, c.method, c.path)
		if res.StatusCode != c.code {
			t.Errorf("%s %s = %d %s, want %d", c.method, c.path, res.StatusCode, body, c.code)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(body, w) {
				t.Errorf("%s %s lacks %s: %s", c.method, c.path, w, body)
			}
		}
	}
	if s := strings.Join(log, "; "); !strings.Contains(s, "list failed mail") || !strings.Contains(s, "retry 7") || !strings.Contains(s, "cancel 7") || !strings.Contains(s, "run nightly") {
		t.Errorf("calls: %s", s)
	}
	if res, body := serve(t, h, "GET", "/_tenon/api/jobs"); res.StatusCode != 200 || strings.Contains(body, `"finished_at":"0001`) {
		t.Errorf("zero times must be omitted: %s", body)
	}
}

func TestJobsAPINoModule(t *testing.T) {
	h := API(Source{Routes: fixed(`[]`), Config: fixed(`[]`)})
	for _, p := range []string{"GET /_tenon/api/jobs", "GET /_tenon/api/jobs/1", "GET /_tenon/api/jobs/schedules", "POST /_tenon/api/jobs/1/retry", "POST /_tenon/api/jobs/delete-finished"} {
		m, path, _ := strings.Cut(p, " ")
		if res, body := serve(t, h, m, path); res.StatusCode != 404 || body != `{"error":"no jobs"}` {
			t.Errorf("%s = %d %s", p, res.StatusCode, body)
		}
	}
}

// TestChanged: a burst gives one post at once and one at the end of the
// window, never more than two a second.
func TestChanged(t *testing.T) {
	dir, err := os.MkdirTemp("", "dv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	var posts atomic.Int64
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		if r.Method == "POST" && r.URL.Path == "/jobs" {
			posts.Add(1)
		}
		w.WriteHeader(204)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })

	changed := Changed(sock)
	begin := time.Now()
	for range 1000 {
		changed()
	}
	if d := time.Since(begin); d > 100*time.Millisecond {
		t.Errorf("1000 calls took %v: the caller must not wait", d)
	}
	time.Sleep(200 * time.Millisecond)
	if n := posts.Load(); n != 1 {
		t.Errorf("%d posts during the window, want 1", n)
	}
	time.Sleep(800 * time.Millisecond)
	if n := posts.Load(); n != 2 {
		t.Errorf("%d posts after the burst, want 2 (the trailing one)", n)
	}
	changed()
	time.Sleep(200 * time.Millisecond)
	if n := posts.Load(); n != 3 {
		t.Errorf("%d posts after an idle call, want 3", n)
	}
}
