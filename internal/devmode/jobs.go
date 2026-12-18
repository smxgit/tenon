//go:build tenondev

package devmode

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/smxgit/tenon/internal/devhook"
)

// jobJSON is a job of the dev API; Args only in the detail.
type jobJSON struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Queue       string    `json:"queue"`
	State       string    `json:"state"`
	Attempt     int       `json:"attempt"`
	MaxAttempts int       `json:"max_attempts"`
	RunAt       time.Time `json:"run_at,omitzero"`
	CreatedAt   time.Time `json:"created_at,omitzero"`
	FinishedAt  time.Time `json:"finished_at,omitzero"`
	LastError   string    `json:"last_error"`
	Args        *string   `json:"args,omitempty"`
}

func toJSON(j devhook.Job, args bool) jobJSON {
	out := jobJSON{ID: j.ID, Name: j.Name, Queue: j.Queue, State: j.State, Attempt: j.Attempt, MaxAttempts: j.MaxAttempts,
		RunAt: j.RunAt.UTC(), CreatedAt: j.CreatedAt.UTC(), LastError: j.LastError}
	if !j.FinishedAt.IsZero() {
		out.FinishedAt = j.FinishedAt.UTC()
	}
	if args {
		a := string(j.Args)
		out.Args = &a
	}
	return out
}

type scheduleJSON struct {
	Name     string    `json:"name"`
	Spec     string    `json:"spec"`
	Timezone string    `json:"timezone"`
	Next     time.Time `json:"next,omitzero"`
	Last     time.Time `json:"last,omitzero"`
}

// jobsRoutes adds the jobs routes of the dev API to mux.
func jobsRoutes(mux *http.ServeMux, s devhook.JobsSource) {
	handle := func(pattern string, f func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if s.List == nil {
				writeOr(w, nil, "no jobs")
				return
			}
			writeOr(w, func() ([]byte, error) {
				v, err := f(r)
				if err != nil {
					return nil, err
				}
				return json.Marshal(v)
			}, "")
		})
	}
	id := func(r *http.Request) (int64, error) {
		n, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || n <= 0 {
			return 0, errBadRequest
		}
		return n, nil
	}
	handle("GET /_tenon/api/jobs", func(r *http.Request) (any, error) {
		q := r.URL.Query()
		jobs, err := s.List(r.Context(), q.Get("state"), q.Get("queue"))
		if err != nil {
			return nil, err
		}
		stats, err := s.Stats(r.Context())
		if err != nil {
			return nil, err
		}
		out := struct {
			Stats map[string]map[string]int `json:"stats"`
			Jobs  []jobJSON                 `json:"jobs"`
		}{stats, []jobJSON{}}
		if out.Stats == nil {
			out.Stats = map[string]map[string]int{}
		}
		for _, j := range jobs {
			out.Jobs = append(out.Jobs, toJSON(j, false))
		}
		return out, nil
	})
	handle("GET /_tenon/api/jobs/{id}", func(r *http.Request) (any, error) {
		n, err := id(r)
		if err != nil {
			return nil, err
		}
		j, err := s.Get(r.Context(), n)
		if err != nil {
			return nil, err
		}
		return toJSON(j, true), nil
	})
	handle("GET /_tenon/api/jobs/schedules", func(r *http.Request) (any, error) {
		list, err := s.Schedules(r.Context())
		if err != nil {
			return nil, err
		}
		out := []scheduleJSON{}
		for _, sc := range list {
			out = append(out, scheduleJSON{sc.Name, sc.Spec, sc.Timezone, sc.Next.UTC(), sc.Last.UTC()})
		}
		return out, nil
	})
	ok := map[string]bool{"ok": true}
	for verb, f := range map[string]func(context.Context, int64) error{"retry": s.Retry, "cancel": s.Cancel} {
		handle("POST /_tenon/api/jobs/{id}/"+verb, func(r *http.Request) (any, error) {
			n, err := id(r)
			if err != nil {
				return nil, err
			}
			return ok, f(r.Context(), n)
		})
	}
	handle("POST /_tenon/api/jobs/schedules/{name}/run", func(r *http.Request) (any, error) {
		return ok, s.RunSchedule(r.Context(), r.PathValue("name"))
	})
	handle("POST /_tenon/api/jobs/delete-finished", func(r *http.Request) (any, error) {
		n, err := s.DeleteFinished(r.Context())
		return map[string]int{"deleted": n}, err
	})
}

// errBadRequest answers 400.
var errBadRequest = errors.New("bad job id")

// changeWindow is the shortest time between two posts of Changed.
const changeWindow = 500 * time.Millisecond

// Changed returns the function that tells tenon dev, on its socket, that
// jobs changed. It posts at once, then at most once per window: calls
// inside a window give one post at its end, so the last change is always
// told. It never waits for tenon dev.
func Changed(socket string) func() {
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		}},
	}
	post := func() {
		res, err := client.Post("http://tenon-dev/jobs", "application/json", bytes.NewReader([]byte("{}")))
		if err == nil {
			res.Body.Close()
		}
	}
	var (
		mu      sync.Mutex
		open    bool // a window is running
		pending bool // a call came during it
	)
	var close func()
	close = func() {
		mu.Lock()
		if !pending {
			open = false
			mu.Unlock()
			return
		}
		pending = false
		mu.Unlock()
		go post()
		time.AfterFunc(changeWindow, close)
	}
	return func() {
		mu.Lock()
		defer mu.Unlock()
		if open {
			pending = true
			return
		}
		open = true
		go post()
		time.AfterFunc(changeWindow, close)
	}
}
