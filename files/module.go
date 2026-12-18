package files

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/web"
)

// Config is the files section: where the local disk keeps files and how
// the public zone is served.
type Config struct {
	// Dir holds the public and private zones, created at startup. In a
	// container, mount a volume there. Unused with another Backend.
	Dir string `cfg:"dir" default:"data/files"`
	// PublicPath is where Tenon serves the public zone.
	PublicPath string `cfg:"public-path" default:"/files"`
	// PublicURL is the base URL of public files when a CDN serves the
	// public zone, such as https://cdn.example.com/files; URL uses it.
	PublicURL string `cfg:"public-url"`
	// DownloadTimeout is how long sending one file may take, in place of
	// server.write-timeout, which would cut large files.
	DownloadTimeout time.Duration `cfg:"download-timeout" default:"30m"`
}

// Option configures the module.
type Option func(*module)

// WithBackend stores files in b instead of the local disk.
func WithBackend(b Backend) Option { return func(m *module) { m.b = b } }

// Module returns the files module. It provides a *Store:
// a.Need[*files.Store](), and serves the public zone.
func Module(opts ...Option) tenon.Module {
	m := &module{}
	for _, o := range opts {
		o(m)
	}
	return m
}

type module struct{ b Backend }

// Install binds files, opens the zones and serves the public one.
func (m *module) Install(a *tenon.App) error {
	c, err := config.BindErr[Config](a.Config(), "files")
	if err != nil {
		return err
	}
	if err := c.check(); err != nil {
		return err
	}
	b := m.b
	if b == nil {
		l, err := newLocal(c.Dir)
		if err != nil {
			return err
		}
		a.Add("files", closer{l})
		b = l
	}
	s := newStore(b, c, a.Logger())
	a.Provide(s)
	a.Router().Handle(http.MethodGet, s.publicPath+"/{key...}", http.HandlerFunc(s.servePublic), web.Public())
	return nil
}

func (c Config) check() error {
	p := c.PublicPath
	if !strings.HasPrefix(p, "/") || p == "/" || strings.ContainsAny(p, "{} \t") ||
		p == "/_tenon" || strings.HasPrefix(p, "/_tenon/") {
		return fmt.Errorf("files.public-path: %q must be a path such as /files, outside /_tenon", p)
	}
	if c.DownloadTimeout <= 0 {
		return fmt.Errorf("files.download-timeout: %v must be positive", c.DownloadTimeout)
	}
	if c.PublicURL != "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return fmt.Errorf("files.public-url: %q must be an http or https URL", c.PublicURL)
		}
	}
	return nil
}

// closer closes the local zones when the application stops.
type closer struct{ l *local }

func (c closer) Stop(context.Context) error { return c.l.Close() }
