//go:build tenondev

package tenon

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"time"

	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/internal/devhook"
	"github.com/smxgit/tenon/internal/devmode"
	"github.com/smxgit/tenon/web"
)

// devAPI is the dev API that tenon dev reads, in builds with the tenondev
// tag.
func devAPI(a *App, cfg *config.Config, router *web.Router) http.Handler {
	s := devmode.Source{
		Routes: func() ([]byte, error) { return routesJSON(router) },
		Config: func() ([]byte, error) { return configJSON(cfg) },
	}
	if d := a.db; d != nil {
		s.Migrations = func(ctx context.Context) ([]byte, error) { return migrationsJSON(ctx, d) }
		s.MigrateUp = func(ctx context.Context) ([]byte, error) { return migrateUpJSON(ctx, d) }
	}
	if m := devhook.Mail(a); m.Names != nil {
		s.MailNames = func() ([]byte, error) {
			type name struct {
				Name string `json:"name"`
			}
			out := []name{}
			for _, n := range m.Names() {
				out = append(out, name{n})
			}
			return json.Marshal(out)
		}
		s.MailPreview = func(n string) ([]byte, error) {
			p, ok := m.Render(n)
			if !ok {
				return nil, devmode.ErrNotFound
			}
			return json.Marshal(struct {
				Name    string `json:"name"`
				Subject string `json:"subject"`
				HTML    string `json:"html"`
				Text    string `json:"text"`
				Error   string `json:"error,omitzero"`
			}{p.Name, p.Subject, p.HTML, p.Text, p.Error})
		}
	}
	s.Jobs = devhook.Jobs(a)
	return devmode.API(s)
}

func init() { devhook.Enable() }

// devSetup sets the dev hooks of a before wiring: under tenon dev, with
// the dev profile, e-mail goes to tenon dev's socket instead of SMTP.
func devSetup(a *App, cfg *config.Config, env []string) {
	if sock := lookupEnv(env, devmode.SocketVar); sock != "" && cfg.Active("dev") {
		devhook.SetCapture(a, devmode.Capture(sock))
		devhook.SetJobsChanged(a, devmode.Changed(sock))
	}
}

type migrationEntry struct {
	Version   int64  `json:"version"`
	Name      string `json:"name"`
	File      string `json:"file"`
	Applied   bool   `json:"applied"`
	AppliedAt string `json:"applied_at,omitzero"`
}

// migrationsJSON is the state of every migration; empty when the
// application sets no migrations.
func migrationsJSON(ctx context.Context, d *database) ([]byte, error) {
	out := []migrationEntry{}
	if d.migrations != nil {
		st, err := d.db.MigrationStatus(ctx, d.migrations)
		if err != nil {
			return nil, err
		}
		for _, m := range st {
			e := migrationEntry{Version: m.Version, Name: m.Name, File: m.File, Applied: m.Applied}
			if m.Applied {
				e.AppliedAt = m.AppliedAt.Format(time.RFC3339)
			}
			out = append(out, e)
		}
	}
	return json.Marshal(out)
}

// migrateUpJSON applies the pending migrations: {"applied":[files]}.
func migrateUpJSON(ctx context.Context, d *database) ([]byte, error) {
	applied := []string{}
	if d.migrations != nil {
		done, err := d.db.Migrate(ctx, d.migrations)
		for _, m := range done {
			applied = append(applied, m.File)
		}
		if err != nil {
			return nil, err
		}
	}
	return json.Marshal(struct {
		Applied []string `json:"applied"`
	}{applied})
}
