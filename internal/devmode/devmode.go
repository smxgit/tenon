//go:build tenondev

// Package devmode is the code that only dev builds hold: binaries that
// tenon dev builds with the tenondev tag. Production builds link none of
// it, and tenon build refuses a binary that holds Marker.
package devmode

import (
	"context"
	"encoding/json/v2"
	"errors"
	"net/http"

	"github.com/smxgit/tenon/internal/devhook"
)

// Marker is in every binary built with the tenondev tag, and in no other.
// Every answer of the dev API carries it, which keeps it in the binary.
const Marker = "tenon-devmode-3f9c2b7e"

// Source is what the dev API reads from the application. Each function
// returns JSON. Migrations and MigrateUp are nil when the application
// opens no database.
type Source struct {
	// Routes returns the routes, as TENON_INSPECT=routes prints them.
	Routes func() ([]byte, error)
	// Config returns the resolved configuration, secrets masked, as
	// TENON_INSPECT=config prints it.
	Config func() ([]byte, error)
	// Migrations returns the state of every migration.
	Migrations func(ctx context.Context) ([]byte, error)
	// MigrateUp applies the pending migrations and returns those applied.
	MigrateUp func(ctx context.Context) ([]byte, error)
	// MailNames lists the mail templates, [{"name":…}]; MailPreview
	// renders one with its sample data, or returns ErrNotFound. Both are
	// nil when the application installs no mail module.
	MailNames   func() ([]byte, error)
	MailPreview func(name string) ([]byte, error)
	// Jobs is the jobs module's source; zero when the application
	// installs none.
	Jobs devhook.JobsSource
}

// ErrNotFound answers 404.
var ErrNotFound = errors.New("not found")

// API returns the dev API: GET /_tenon/api/routes, /_tenon/api/config,
// /_tenon/api/migrations, /_tenon/api/mail/preview[/{name}], POST
// /_tenon/api/migrations/up, and the jobs routes: GET /_tenon/api/jobs,
// /jobs/{id}, /jobs/schedules, POST /jobs/{id}/retry, /jobs/{id}/cancel,
// /jobs/schedules/{name}/run and /jobs/delete-finished.
func API(s Source) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_tenon/api/routes", func(w http.ResponseWriter, r *http.Request) {
		write(w, s.Routes)
	})
	mux.HandleFunc("GET /_tenon/api/config", func(w http.ResponseWriter, r *http.Request) {
		write(w, s.Config)
	})
	mux.HandleFunc("GET /_tenon/api/migrations", func(w http.ResponseWriter, r *http.Request) {
		write(w, withContext(r, s.Migrations))
	})
	mux.HandleFunc("POST /_tenon/api/migrations/up", func(w http.ResponseWriter, r *http.Request) {
		write(w, withContext(r, s.MigrateUp))
	})
	mux.HandleFunc("GET /_tenon/api/mail/preview", func(w http.ResponseWriter, r *http.Request) {
		writeOr(w, s.MailNames, "no mail")
	})
	mux.HandleFunc("GET /_tenon/api/mail/preview/{name}", func(w http.ResponseWriter, r *http.Request) {
		var f func() ([]byte, error)
		if s.MailPreview != nil {
			f = func() ([]byte, error) { return s.MailPreview(r.PathValue("name")) }
		}
		writeOr(w, f, "no mail")
	})
	jobsRoutes(mux, s.Jobs)
	return mux
}

// withContext binds f to the request's context; nil stays nil.
func withContext(r *http.Request, f func(context.Context) ([]byte, error)) func() ([]byte, error) {
	if f == nil {
		return nil
	}
	return func() ([]byte, error) { return f(r.Context()) }
}

// write answers with what f returns; a nil f means no database.
func write(w http.ResponseWriter, f func() ([]byte, error)) { writeOr(w, f, "no database") }

// writeOr answers with what f returns; a nil f answers 404 with missing.
func writeOr(w http.ResponseWriter, f func() ([]byte, error), missing string) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Tenon-Devmode", Marker)
	h.Set("Cache-Control", "no-store")
	if f == nil {
		w.WriteHeader(http.StatusNotFound)
		e, _ := json.Marshal(map[string]string{"error": missing})
		w.Write(e)
		return
	}
	b, err := f()
	if errors.Is(err, ErrNotFound) || errors.Is(err, devhook.ErrNotFound) {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"not found"}`))
		return
	}
	status := 0
	switch {
	case errors.Is(err, devhook.ErrConflict):
		status = http.StatusConflict
	case errors.Is(err, errBadRequest):
		status = http.StatusBadRequest
	}
	if status != 0 {
		w.WriteHeader(status)
		e, _ := json.Marshal(map[string]string{"error": err.Error()})
		w.Write(e)
		return
	}
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		e, _ := json.Marshal(map[string]string{"error": err.Error()})
		w.Write(e)
		return
	}
	w.Write(b)
}
