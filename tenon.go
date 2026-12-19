package tenon

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/smxgit/tenon/app"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/internal/devhook"
	"github.com/smxgit/tenon/observe"
	"github.com/smxgit/tenon/security"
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
	// sessions is the session store; nil means memory.
	sessions security.SessionStore
	// db is the database component, if the application has one.
	db *database
	// installErrs are the errors of [App.Install], reported after wiring.
	installErrs []error
	// onShutdown are the functions of [App.OnShutdown].
	onShutdown []func()
}

// OnShutdown registers f to run, in its own goroutine, when the server's
// shutdown begins: after /readyz turns red and the drain delay, before the
// wait for in-flight requests. Long-lived responses such as event streams
// end there, so that they do not hold the shutdown until its timeout.
func (a *App) OnShutdown(f func()) { a.onShutdown = append(a.onShutdown, f) }

// SessionStore sets where sessions are kept. The default keeps them in
// memory, which suits a single instance: use a shared store when several
// instances serve the application, such as security.NewSQLStore(db). A
// store that has Start or Stop methods is registered as the component
// "sessions": call SessionStore after Database, so that it starts after
// the database and stops before it.
func (a *App) SessionStore(s security.SessionStore) {
	a.sessions = s
	_, starts := s.(app.Starter)
	_, stops := s.(app.Stopper)
	if starts || stops {
		a.Add("sessions", s)
	}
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

// Access sets the access rule of every route that does not declare its
// own: web.Public(), or web.Require(rule). Without it, each route or group
// must declare one (default deny). Call it before declaring routes.
func (a *App) Access(o web.Option) { a.router.Access(o) }

// Layout sets the layout of HTML routes: a templ function
// func(templ.Component) templ.Component as it is, or
// web.TemplateLayout(t, "layout") for html/template.
func (a *App) Layout[C web.View](layout func(C) C) { a.router.SetLayout(web.LayoutOf(layout)) }

// Group returns a group of routes under prefix sharing options, such as an
// access rule: a.Group("/admin", web.Require(isAdmin)).
func (a *App) Group(prefix string, opts ...web.Option) *web.Group {
	return a.router.Group(prefix, opts...)
}

// Mount registers the routes of a controller, a type whose methods carry
// //tenon:get, //tenon:post... directives (see web.Controller). opts apply
// to all its routes: a.Mount(&Admin{}, web.Require(isAdmin)).
func (a *App) Mount(c web.Controller, opts ...web.Option) { a.router.Mount(c, opts...) }

// Page serves the fixed view v at pattern, inside the layout.
func (a *App) Page(pattern string, v web.View, opts ...web.Option) {
	a.router.Page(pattern, v, opts...)
}

// GET registers a typed handler. A handler that returns a web.View answers
// HTML (with the layout, or the fragment alone for htmx); any other output
// is sent as JSON.
func (a *App) GET[In any, PIn interface {
	*In
	web.Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...web.Option) {
	web.Register[In, PIn](a.router.Root(), http.MethodGet, pattern, h, opts...)
}

// POST registers a typed handler; see [App.GET].
func (a *App) POST[In any, PIn interface {
	*In
	web.Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...web.Option) {
	web.Register[In, PIn](a.router.Root(), http.MethodPost, pattern, h, opts...)
}

// PUT registers a typed handler; see [App.GET].
func (a *App) PUT[In any, PIn interface {
	*In
	web.Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...web.Option) {
	web.Register[In, PIn](a.router.Root(), http.MethodPut, pattern, h, opts...)
}

// PATCH registers a typed handler; see [App.GET].
func (a *App) PATCH[In any, PIn interface {
	*In
	web.Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...web.Option) {
	web.Register[In, PIn](a.router.Root(), http.MethodPatch, pattern, h, opts...)
}

// DELETE registers a typed handler; see [App.GET].
func (a *App) DELETE[In any, PIn interface {
	*In
	web.Binder
}, Out any](pattern string, h func(context.Context, In) (Out, error), opts ...web.Option) {
	web.Register[In, PIn](a.router.Root(), http.MethodDelete, pattern, h, opts...)
}

// Static serves the files of fsys under prefix with fingerprinted URLs;
// see [web.Router.Static]. Pass web.Public() for ordinary assets.
func (a *App) Static(prefix string, fsys fs.FS, opts ...web.Option) *web.Assets {
	return a.router.Static(prefix, fsys, opts...)
}

// securityConfig sets the protections of every response: Content-Security-Policy,
// HSTS, CSRF and session timeouts. Every protection is on by default; see
// the security package. It is the "security" section.
type securityConfig struct {
	// CSP is the Content-Security-Policy ({nonce} is replaced per request);
	// "off" disables it.
	CSP  string              `cfg:"csp"`
	HSTS security.HSTSConfig `cfg:"hsts"`
	CSRF security.CSRFConfig `cfg:"csrf"`
	// Session sets the session timeouts.
	Session security.SessionConfig `cfg:"session"`
}

// siteConfig sets site-wide web settings: the favicon, and with webConfig
// the size limit of request bodies. It is the "web" section; webConfig is
// in "server".
type siteConfig struct {
	// Favicon is the favicon's path in the static files, such as
	// icons/logo.svg; by default favicon.svg, .ico or .png, else Tenon's.
	Favicon string
}

// Option configures [Run] and [RunContext].
type Option func(*options)

type options struct {
	config     config.Options
	files      fs.FS
	logOut     io.Writer
	inspectOut io.Writer
	onListen   func(app, management net.Addr)
}

// WithConfig sets how configuration is loaded: files, environment,
// arguments. By default everything comes from the process.
func WithConfig(o config.Options) Option {
	return func(opts *options) {
		files, dotfs := opts.config.FS, opts.config.DotEnvFS
		opts.config = o
		if o.FS == nil {
			opts.config.FS = files
		}
		if o.DotEnvFS == nil {
			opts.config.DotEnvFS = dotfs
		}
	}
}

// Embed gives the application its embedded files: config/ holds the
// configuration (application*.yaml), static/ is served under /static with
// fingerprinted URLs (public: these files are for browsers). Either may be
// absent. .env files are still read from the working directory, under the
// dev profile.
//
//	//go:embed config static
//	var assets embed.FS
//
//	func main() { tenon.Run(wire, tenon.Embed(assets)) }
func Embed(files fs.FS) Option {
	return func(opts *options) {
		opts.files = files
		if sub, ok := subDir(files, "config"); ok && opts.config.FS == nil {
			opts.config.FS = sub
			// .env holds local values and is never embedded: it stays in
			// the working directory.
			if opts.config.DotEnvFS == nil {
				opts.config.DotEnvFS = os.DirFS(".")
			}
		}
	}
}

// subDir returns the directory dir of fsys, if it exists.
func subDir(fsys fs.FS, dir string) (fs.FS, bool) {
	if fsys == nil {
		return nil, false
	}
	info, err := fs.Stat(fsys, dir)
	if err != nil || !info.IsDir() {
		return nil, false
	}
	sub, err := fs.Sub(fsys, dir)
	return sub, err == nil
}

// WithLogOutput sends logs to w instead of standard output.
func WithLogOutput(w io.Writer) Option {
	return func(opts *options) { opts.logOut = w }
}

// WithInspectOutput sends what TENON_INSPECT and TENON_MIGRATE print to
// w instead of standard output.
func WithInspectOutput(w io.Writer) Option {
	return func(opts *options) { opts.inspectOut = w }
}

// OnListen calls f with the listening addresses once both servers listen,
// before components start. Tools and tests use it with port 0.
func OnListen(f func(app, management net.Addr)) Option {
	return func(opts *options) { opts.onListen = f }
}

// openAPIConfig serves the OpenAPI 3.1 document of the JSON routes on the
// management port. It is the "management.openapi" section.
type openAPIConfig struct {
	// Enabled serves the OpenAPI document of the JSON routes at
	// /openapi.json on the management port.
	Enabled bool `cfg:"enabled" default:"true"`
	// Title and Version go into the document's info object.
	Title string `cfg:"title" default:"API"`
	// Version defaults to the application's version, Version().
	Version string `cfg:"version"`
	// Description is optional; CommonMark.
	Description string `cfg:"description"`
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
	// MaxBodyBytes limits the size of request bodies.
	MaxBodyBytes int64 `cfg:"max-body-bytes" default:"1048576"`
	// UploadTimeout is how long a route that takes files may spend reading
	// its request and writing its response, in place of read-timeout and
	// write-timeout.
	UploadTimeout time.Duration `cfg:"upload-timeout" default:"5m"`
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
	o := options{logOut: os.Stdout, inspectOut: os.Stdout}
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
	siteCfg := config.Bind[siteConfig](cfg, "web")
	secCfg := config.Bind[securityConfig](cfg, "security")
	shutCfg := config.Bind[shutdownConfig](cfg, "server.shutdown")
	mgmtCfg := config.Bind[server.ManagementConfig](cfg, "management")
	apiCfg := config.Bind[openAPIConfig](cfg, "management.openapi")
	inspect := lookupEnv(o.config.Env, config.InspectVar)
	if inspect != "" && !slices.Contains([]string{"routes", "openapi", "config", "doctor"}, inspect) {
		return fmt.Errorf("%s=%q: want routes, openapi, config or doctor", config.InspectVar, inspect)
	}
	// tenon doctor checks a configuration before deployment: values the
	// deployment provides are listed, not errors.
	var missing []string
	var unknown []*config.UnknownKeyError
	checkErr := func(err error) error {
		if inspect != "doctor" {
			return err
		}
		// The last call sees every error: it replaces the lists.
		var rest error
		missing, unknown, rest = splitDoctor(err)
		return rest
	}
	if err := checkErr(cfg.Err()); err != nil {
		return err
	}
	migrateMode := lookupEnv(o.config.Env, data.MigrateVar)
	if inspect != "" && migrateMode != "" {
		return fmt.Errorf("%s and %s are both set", config.InspectVar, data.MigrateVar)
	}
	if inspect != "" || migrateMode != "" {
		o.logOut = io.Discard // the description alone goes to the output
	}
	log, err := observe.NewLogger(o.logOut, logCfg)
	if err != nil {
		return err
	}

	router := web.NewRouter(web.RouterOptions{Logger: log, MaxBodyBytes: webCfg.MaxBodyBytes, UploadTimeout: webCfg.UploadTimeout, Favicon: siteCfg.Favicon})
	// Resolve the client first: everything after sees its address and scheme.
	proxies, err := web.ProxyHeaders(srvCfg.TrustedProxies, srvCfg.ProxyHeaders)
	if err != nil {
		return err
	}
	compCfg := config.Bind[web.CompressionConfig](cfg, "server.compression")
	if compCfg.MinSize < 0 {
		return fmt.Errorf("server.compression.min-size: %d must not be negative", compCfg.MinSize)
	}
	// Everything below is compressed: pages, fragments, JSON, errors.
	router.Use(proxies, observe.RequestID, web.Compression(compCfg))
	headers, err := security.Headers(security.HeadersConfig{CSP: secCfg.CSP, HSTS: secCfg.HSTS})
	if err != nil {
		return err
	}
	csrf, err := security.CSRF(secCfg.CSRF)
	if err != nil {
		return err
	}
	// Sessions are built after wiring, once the store is known, but sit
	// before the application's own middleware so that it sees them.
	var sessions func(http.Handler) http.Handler
	router.Use(headers, csrf, func(next http.Handler) http.Handler { return sessions(next) })
	health := observe.NewHealth(log, 0)
	a := &App{lc: app.New(), cfg: cfg, log: log, router: router, health: health}

	devSetup(a, cfg, o.config.Env)
	defer devhook.Forget(a)
	if err := runWire(wire, a); err != nil {
		return err
	}
	sessions, err = security.Sessions(security.SessionOptions{
		SessionConfig: secCfg.Session, Store: a.sessions, Log: log,
		Insecure: cfg.Active("dev"), // plain HTTP on localhost while developing
	})
	if err != nil {
		return err
	}
	// Embedded static/ files are for browsers: public, whatever a.Access says.
	if static, ok := subDir(o.files, "static"); ok {
		router.Static("/static", static, web.Public())
	}
	if err := checkErr(errors.Join(cfg.Err(), cfg.CheckUnused())); err != nil {
		return fmt.Errorf("configuration:\n%w", err)
	}
	if inspect == "doctor" {
		return describeDoctor(o.inspectOut, cfg, missing, unknown, srvCfg, secCfg, logCfg)
	}
	if inspect != "" {
		// The wiring ran; nothing starts and nothing listens.
		return describe(o.inspectOut, inspect, cfg, router, apiCfg)
	}
	if migrateMode != "" {
		// The wiring ran; the migrations run, nothing else starts.
		return migrate(ctx, o.inspectOut, migrateMode, a.db)
	}

	env := server.Env{Dev: cfg.Active("dev"), Port: lookupEnv(o.config.Env, "PORT")}
	srv, err := server.New(srvCfg, env, router, log)
	if err != nil {
		return err
	}
	health.Add("tls", srv) // fails when an ACME certificate was not renewed in time
	for _, f := range a.onShutdown {
		srv.OnShutdown(f)
	}
	mux := http.NewServeMux()
	mux.Handle("/livez", health.LivezHandler())
	mux.Handle("/readyz", health.ReadyzHandler())
	if apiCfg.Enabled {
		spec, err := router.OpenAPI(web.OpenAPIInfo{Title: apiCfg.Title, Version: cmp.Or(apiCfg.Version, Version()), Description: apiCfg.Description})
		if err != nil {
			return err
		}
		mux.Handle("GET /openapi.json", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			_, _ = w.Write(spec)
		}))
	}
	if h := devAPI(a, cfg, router); h != nil && strings.HasPrefix(mgmtCfg.Addr, "unix:") {
		mux.Handle("/_tenon/api/", h) // dev builds under tenon dev only
	}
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

// describe writes what TENON_INSPECT asks for, as JSON.
func describe(w io.Writer, what string, cfg *config.Config, router *web.Router, api openAPIConfig) error {
	var b []byte
	var err error
	switch what {
	case "openapi":
		b, err = router.OpenAPI(web.OpenAPIInfo{Title: api.Title, Version: cmp.Or(api.Version, Version()), Description: api.Description})
	case "routes":
		b, err = routesJSON(router)
	case "config":
		b, err = configJSON(cfg)
	}
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// splitDoctor separates the required keys without a value and the
// unknown keys from the other errors in err.
func splitDoctor(err error) (missing []string, unknown []*config.UnknownKeyError, rest error) {
	var others []error
	var visit func(error)
	visit = func(err error) {
		switch e := err.(type) {
		case *config.RequiredError:
			missing = append(missing, e.Key)
			return
		case *config.UnknownKeyError:
			unknown = append(unknown, e)
			return
		}
		if j, ok := err.(interface{ Unwrap() []error }); ok {
			for _, e := range j.Unwrap() {
				visit(e)
			}
			return
		}
		if err != nil {
			others = append(others, err)
		}
	}
	visit(err)
	slices.Sort(missing)
	return slices.Compact(missing), unknown, errors.Join(others...)
}

// describeDoctor writes what tenon doctor checks, as JSON.
func describeDoctor(w io.Writer, cfg *config.Config, missing []string, unknown []*config.UnknownKeyError, srv server.Config, sec securityConfig, log observe.LogConfig) error {
	type unknownKey struct {
		Key    string `json:"key,omitempty"`
		Var    string `json:"var,omitempty"`
		Origin string `json:"origin"`
	}
	unknownKeys := []unknownKey{}
	for _, u := range unknown {
		unknownKeys = append(unknownKeys, unknownKey{u.Key, u.Var, u.Origin})
	}
	b, err := json.Marshal(struct {
		Profiles       []string     `json:"profiles"`
		Missing        []string     `json:"missing"`
		Unknown        []unknownKey `json:"unknown"`
		TLSMode        string       `json:"tls_mode"`
		TrustedProxies int          `json:"trusted_proxies"`
		CSRFOff        bool         `json:"csrf_off"`
		LogLevel       string       `json:"log_level"`
	}{cfg.Profiles(), missing, unknownKeys, srv.TLS.Mode, len(srv.TrustedProxies), sec.CSRF.Off, strings.ToLower(log.Level.String())})
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}

// runWire calls wire and turns a panic, such as a missing dependency in
// Need, into an error.
func runWire(wire func(a *App) error, a *App) (err error) {
	defer func() {
		if r := recover(); r != nil {
			// A failed Install often causes the panic, as Need of what it
			// should have provided: keep its error, which says why.
			err = fmt.Errorf("wiring: %w", errors.Join(append(slices.Clone(a.installErrs), fmt.Errorf("%v", r))...))
		}
	}()
	err = errors.Join(append([]error{wire(a)}, a.installErrs...)...)
	if err != nil {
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

// Version is the version of the application's module, as the go command
// wrote it into the binary: the git tag of the commit, such as v1.2.0, a
// pseudo-version between tags, with +dirty when files were modified.
// Without one (go run, tests), it is "(devel)".
func Version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

// routesJSON is the routes as TENON_INSPECT=routes prints them.
func routesJSON(router *web.Router) ([]byte, error) {
	type route struct {
		Method      string `json:"method"`
		Pattern     string `json:"pattern"`
		Access      string `json:"access"`
		Input       string `json:"input,omitempty"`
		Output      string `json:"output,omitempty"`
		HTML        bool   `json:"html,omitzero"`
		ReflectJSON bool   `json:"reflect_json,omitzero"`
	}
	var rs []route
	for _, r := range router.Routes() {
		rs = append(rs, route{r.Method, r.Pattern, r.Access, r.Input, r.Output, r.HTML, r.ReflectJSON})
	}
	return json.Marshal(rs)
}

// configJSON is the resolved configuration as TENON_INSPECT=config prints
// it, secrets masked.
func configJSON(cfg *config.Config) ([]byte, error) {
	type entry struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Origin string `json:"origin"`
		Secret bool   `json:"secret,omitzero"`
	}
	var es []entry
	for _, e := range cfg.Entries() {
		es = append(es, entry{e.Key, e.Value, e.Origin, e.Secret})
	}
	return json.Marshal(es)
}
