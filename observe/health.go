package observe

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// DefaultCheckTimeout bounds each health check when [NewHealth] gets no
// timeout.
const DefaultCheckTimeout = 5 * time.Second

// HealthChecker is implemented by components whose health decides whether
// the application can serve traffic, such as a database pool.
type HealthChecker interface {
	CheckHealth(ctx context.Context) error
}

// Health aggregates health checks. The application is ready once
// [Health.SetReady] is called with true and every check passes; it stops
// being ready as soon as shutdown begins.
type Health struct {
	log     *slog.Logger
	timeout time.Duration
	ready   atomic.Bool

	mu     sync.Mutex
	checks []namedCheck
}

type namedCheck struct {
	name  string
	check HealthChecker
}

// NewHealth returns a Health that logs failed checks to log and gives each
// check timeout to answer (DefaultCheckTimeout if zero or negative). It
// starts not ready.
func NewHealth(log *slog.Logger, timeout time.Duration) *Health {
	if timeout <= 0 {
		timeout = DefaultCheckTimeout
	}
	return &Health{log: log, timeout: timeout}
}

// Add registers a check under name.
func (h *Health) Add(name string, c HealthChecker) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.checks = append(h.checks, namedCheck{name, c})
}

// SetReady marks the application ready (after startup) or not ready (when
// shutdown begins).
func (h *Health) SetReady(ready bool) { h.ready.Store(ready) }

// Status values used in a [Report].
const (
	StatusUp   = "up"
	StatusDown = "down"
)

// Report is the result of [Health.Check].
type Report struct {
	Status string        `json:"status"`
	Checks []CheckResult `json:"checks,omitempty"`
}

// CheckResult is the outcome of one check. Errors are logged, not reported,
// so that the response never leaks internal details.
type CheckResult struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Check runs every check concurrently, each bounded by the timeout, and
// reports up only if all pass.
func (h *Health) Check(ctx context.Context) Report {
	h.mu.Lock()
	checks := append([]namedCheck(nil), h.checks...)
	h.mu.Unlock()

	results := make([]CheckResult, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Go(func() {
			results[i] = CheckResult{Name: c.name, Status: StatusUp}
			if err := h.run(ctx, c); err != nil {
				results[i].Status = StatusDown
				h.log.LogAttrs(ctx, slog.LevelWarn, "health check failed",
					slog.String("check", c.name), slog.String("error", err.Error()))
			}
		})
	}
	wg.Wait()

	report := Report{Status: StatusUp, Checks: results}
	for _, r := range results {
		if r.Status != StatusUp {
			report.Status = StatusDown
		}
	}
	return report
}

// run calls one check with the timeout. A check that ignores its context
// is abandoned when the timeout expires.
func (h *Health) run(ctx context.Context, c namedCheck) (err error) {
	ctx, cancel := context.WithTimeout(ctx, h.timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("panic: %v", r)
			}
		}()
		done <- c.check.CheckHealth(ctx)
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// LivezHandler answers 200 while the process can serve HTTP. It runs no
// check: restarting the process does not fix a failing dependency.
func (h *Health) LivezHandler() http.Handler {
	return healthEndpoint(func(*http.Request) (int, Report) {
		return http.StatusOK, Report{Status: StatusUp}
	})
}

// ReadyzHandler answers 200 when the application is ready and every check
// passes, 503 otherwise.
func (h *Health) ReadyzHandler() http.Handler {
	return healthEndpoint(func(r *http.Request) (int, Report) {
		if !h.ready.Load() {
			return http.StatusServiceUnavailable, Report{Status: StatusDown}
		}
		report := h.Check(r.Context())
		if report.Status != StatusUp {
			return http.StatusServiceUnavailable, report
		}
		return http.StatusOK, report
	})
}

func healthEndpoint(f func(*http.Request) (int, Report)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		status, report := f(r)
		body, err := json.Marshal(report)
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(status)
		if r.Method == http.MethodGet {
			_, _ = w.Write(append(body, '\n'))
		}
	})
}
