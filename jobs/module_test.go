package jobs_test

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/internal/devhook"
	"github.com/smxgit/tenon/jobs"
)

type sqliteName struct{ data.Dialect }

func (sqliteName) Name() string { return "sqlite" }

const serverYAML = "server:\n  addr: 127.0.0.1:0\nmanagement:\n  addr: 127.0.0.1:0\n"

func install(t *testing.T, yaml string) (*jobs.Queue, error) {
	t.Helper()
	var q *jobs.Queue
	db := data.New((*sql.DB)(nil), sqliteName{})
	err := tenon.RunContext(context.Background(), func(a *tenon.App) error {
		a.Install(jobs.Module(db))
		q, _ = a.Lookup[*jobs.Queue]()
		return nil
	}, tenon.WithConfig(config.Options{
		FS:  fstest.MapFS{"application.yaml": {Data: []byte(yaml)}},
		Env: []string{"TENON_PROFILE=dev", "TENON_INSPECT=routes"}, Args: []string{}, SecretDirs: []string{},
	}), tenon.WithLogOutput(io.Discard), tenon.WithInspectOutput(io.Discard))
	return q, err
}

func TestModuleConfig(t *testing.T) {
	if _, err := install(t, serverYAML+"jobs:\n  timezone: Mars/Base\n"); err == nil || !strings.Contains(err.Error(), "jobs.timezone") {
		t.Errorf("bad zone: %v", err)
	}
	if _, err := install(t, serverYAML+"jobs:\n  queues:\n    mail: 0\n"); err == nil || !strings.Contains(err.Error(), "jobs.queues.mail") {
		t.Errorf("zero workers: %v", err)
	}
	q, err := install(t, serverYAML+"jobs:\n  queues:\n    default: 4\n    mail: 2\n  timeout: 1m\n")
	if err != nil || q == nil {
		t.Errorf("valid config: %v, %v", q, err)
	}
}

// TestModuleDevHooks: under tenon dev the module hands the Dev UI its
// source, and notifies the changed hook.
func TestModuleDevHooks(t *testing.T) {
	devhook.Enable()
	var src devhook.JobsSource
	err := tenon.RunContext(context.Background(), func(a *tenon.App) error {
		a.Install(jobs.Module(data.New((*sql.DB)(nil), sqliteName{})))
		src = devhook.Jobs(a)
		return nil
	}, tenon.WithConfig(config.Options{
		FS:  fstest.MapFS{"application.yaml": {Data: []byte(serverYAML)}},
		Env: []string{"TENON_PROFILE=dev", "TENON_INSPECT=routes"}, Args: []string{}, SecretDirs: []string{},
	}), tenon.WithLogOutput(io.Discard), tenon.WithInspectOutput(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if src.List == nil || src.Get == nil || src.Stats == nil || src.Schedules == nil || src.Retry == nil ||
		src.Cancel == nil || src.RunSchedule == nil || src.DeleteFinished == nil {
		t.Errorf("incomplete source: %+v", src)
	}
	if err := src.RunSchedule(context.Background(), "nope"); !errors.Is(err, devhook.ErrNotFound) {
		t.Errorf("RunSchedule(nope) = %v, want ErrNotFound", err)
	}
}
