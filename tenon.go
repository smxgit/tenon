package tenon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/smxgit/tenon/app"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/observe"
	"github.com/smxgit/tenon/server"
	"github.com/smxgit/tenon/web"
)

// App is the application being wired. Starters receive it to read their
// configuration, register components and routes.
type App struct {
	lc     *app.Lifecycle
	cfg    *config.Config
	log    *slog.Logger
	router *web.Router
	health *observe.Health
}

// Config returns the merged configuration, for [config.Bind].
func (a *App) Config() *config.Config { return a.cfg }

// Logger returns the application logger.
func (a *App) Logger() *slog.Logger { return a.log }

// Router returns the router, for route tables and plain handlers.
func (a *App) Router() *web.Router { return a.router }

// Health returns the health aggregator behind /readyz.
func (a *App) Health() *observe.Health { return a.health }

// Add registers a component under name. It is started in registration
// order and stopped in reverse order (see [app.Starter], [app.Stopper]);
// if it implements [observe.HealthChecker], it takes part in /readyz.
func (a *App) Add(name string, c any) {
	a.lc.Add(name, c)
	if hc, ok := c.(observe.HealthChecker); ok {
		a.health.Add(name, hc)
	}
}

// Provide shares v with other starters during wiring; see [app.Lifecycle.Provide].
func (a *App) Provide[T any](v T) { a.lc.Provide[T](v) }

// Need returns the value of type T shared with Provide, and stops startup
// if there is none; see [app.Lifecycle.Need].
func (a *App) Need[T any]() T { return a.lc.Need[T]() }

// Lookup returns the value of type T shared with Provide, if any.
func (a *App) Lookup[T any]() (T, bool) { return a.lc.Lookup[T]() }

// Use adds middlewares that wrap every request.
func (a *App) Use(mw ...func(http.Handler) http.Handler) { a.router.Use(mw...) }

// API returns a group of JSON routes under prefix, the equivalent of a
// Spring @RestController.
func (a *App) API(prefix string, opts ...web.Option) *web.APIGroup {
	return a.router.API(prefix, opts...)
}

// Pages returns a group of HTML routes under prefix, the equivalent of a
// Spring @Controller.
func (a *App) Pages(prefix string, opts ...web.Option) *web.PageGroup {
	return a.router.Pages(prefix, opts...)
}

// Static serves the files of fsys under prefix with fingerprinted URLs;
// see [web.Router.Static]. Pass web.Public() for ordinary assets.
func (a *App) Static(prefix string, fsys fs.FS, opts ...web.Option) *web.Assets {
	return a.router.Static(prefix, fsys, opts...)
}

// Option configures [Run] and [RunContext].
type Option func(*options)

type options struct {
	config   config.Options
	logOut   io.Writer
	onListen func(app, management net.Addr)
}

// WithConfig sets how configuration is loaded: files, environment,
// arguments. By default everything comes from the process.
func WithConfig(o config.Options) Option {
	return func(opts *options) { opts.config = o }
}

// WithLogOutput sends logs to w instead of standard output.
func WithLogOutput(w io.Writer) Option {
	return func(opts *options) { opts.logOut = w }
}

// OnListen calls f with the listening addresses once both servers listen,
// before components start. Tools and tests use it with port 0.
func OnListen(f func(app, management net.Addr)) Option {
	return func(opts *options) { opts.onListen = f }
}

// shutdownConfig is the "server.shutdown" section.
type shutdownConfig struct {
	// DrainDelay keeps serving after /readyz turns red, so that load
	// balancers stop sending traffic before the server closes.
	DrainDelay time.Duration `cfg:"drain-delay" default:"0s"`
	// Timeout bounds the wait for in-flight requests, then for Stop calls.
	Timeout time.Duration `cfg:"timeout" default:"30s"`
}

// webConfig holds the router settings of the "server" section.
type webConfig struct {
	MaxBodyBytes int64 `cfg:"max-body-bytes" default:"1048576"`
}

// Run wires and runs the application until SIGINT or SIGTERM, then shuts
// it down. On failure it prints the error to standard error and exits with
// status 1.
func Run(wire func(a *App) error, opts ...Option) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := RunContext(ctx, wire, opts...)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tenon:", err)
		os.Exit(1)
	}
}

// RunContext is [Run] without signal handling and exit: it returns when
// ctx is done and shutdown is complete, or when startup fails.
//
// The sequence: load and bind the configuration, run wire, fail on any
// configuration error or unknown key, open the listening sockets, start
// components in order, mark /readyz ready and serve. When ctx is done:
// /readyz turns red, the drain delay passes, in-flight requests finish,
// and components stop in reverse order.
func RunContext(ctx context.Context, wire func(a *App) error, opts ...Option) error {
	o := options{logOut: os.Stdout}
	for _, opt := range opts {
		opt(&o)
	}

	cfg, err := config.Load(ctx, o.config)
	if err != nil {
		return err
	}
	logCfg := config.Bind[observe.LogConfig](cfg, "log")
	srvCfg := config.Bind[server.Config](cfg, "server")
	webCfg := config.Bind[webConfig](cfg, "server")
	shutCfg := config.Bind[shutdownConfig](cfg, "server.shutdown")
	mgmtCfg := config.Bind[server.ManagementConfig](cfg, "management")
	if err := cfg.Err(); err != nil {
		return err
	}
	log, err := observe.NewLogger(o.logOut, logCfg)
	if err != nil {
		return err
	}

	router := web.NewRouter(web.RouterOptions{Logger: log, MaxBodyBytes: webCfg.MaxBodyBytes})
	router.Use(observe.RequestID)
	health := observe.NewHealth(log, 0)
	a := &App{lc: app.New(), cfg: cfg, log: log, router: router, health: health}

	if err := runWire(wire, a); err != nil {
		return err
	}
	if err := errors.Join(cfg.Err(), cfg.CheckUnused()); err != nil {
		return fmt.Errorf("configuration:\n%w", err)
	}

	env := server.Env{Dev: cfg.Active("dev"), Port: lookupEnv(o.config.Env, "PORT")}
	srv, err := server.New(srvCfg, env, router, log)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/livez", health.LivezHandler())
	mux.Handle("/readyz", health.ReadyzHandler())
	mgmt, err := server.NewManagement(mgmtCfg, mux, log)
	if err != nil {
		return err
	}
	if err := srv.Listen(); err != nil {
		return err
	}
	if err := mgmt.Listen(); err != nil {
		_ = srv.Shutdown(context.Background())
		return err
	}
	if o.onListen != nil {
		o.onListen(srv.Addr(), mgmt.Addr())
	}

	serve := func(ctx context.Context) error {
		errc := make(chan error, 2)
		go func() { errc <- srv.Serve() }()
		go func() { errc <- mgmt.Serve() }()
		health.SetReady(true)
		log.Info("started", "profiles", strings.Join(cfg.Profiles(), ","), "routes", len(router.Routes()))

		pending := 2
		var errs []error
		select {
		case <-ctx.Done():
		case err := <-errc:
			pending--
			errs = append(errs, err)
		}
		health.SetReady(false)
		log.Info("shutting down", "drain_delay", shutCfg.DrainDelay.String())
		if shutCfg.DrainDelay > 0 {
			t := time.NewTimer(shutCfg.DrainDelay)
			<-t.C
		}
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutCfg.Timeout)
		defer cancel()
		errs = append(errs, srv.Shutdown(sctx), mgmt.Shutdown(sctx))
		for range pending {
			errs = append(errs, <-errc)
		}
		return errors.Join(errs...)
	}
	// Close the sockets if a component fails to start: Run then never
	// calls serve.
	started := false
	err = a.lc.Run(ctx, func(ctx context.Context) error {
		started = true
		return serve(ctx)
	}, app.WithStopTimeout(shutCfg.Timeout))
	if !started {
		_ = srv.Shutdown(context.Background())
		_ = mgmt.Shutdown(context.Background())
	}
	if err != nil {
		log.Error("stopped with errors", "error", err.Error())
		return err
	}
	log.Info("stopped")
	return nil
}

// runWire calls wire and turns a panic, such as a missing dependency in
// Need, into an error.
func runWire(wire func(a *App) error, a *App) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("wiring: %v", r)
		}
	}()
	if err := wire(a); err != nil {
		return fmt.Errorf("wiring: %w", err)
	}
	return nil
}

// lookupEnv reads name from env (KEY=value strings), or from the process
// when env is nil.
func lookupEnv(env []string, name string) string {
	if env == nil {
		return os.Getenv(name)
	}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == name {
			return v
		}
	}
	return ""
}
