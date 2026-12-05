// Package server runs Tenon's HTTP servers with secure defaults: timeouts
// against slow clients, bounded headers, TLS 1.2 minimum, and no plain HTTP
// unless the configuration says so.
//
// TLS modes in this version: "files" (certificate and key provided) and
// "off" (a proxy terminates TLS; trusted proxies must then be declared).
// Without a mode, startup fails, except under the dev profile, where the
// server listens over HTTP on a loopback address only.
package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/proxyproto"
)

// TLS modes.
const (
	TLSFiles = "files"
	TLSOff   = "off"
)

// Config is the "server" configuration section.
type Config struct {
	// Addr is host:port, or unix:/path/to.sock. If empty: the PORT
	// environment value when set, otherwise :8443 with TLS, :8080 without,
	// and localhost:8080 under the dev profile.
	Addr string `cfg:"addr"`
	// TLS selects how connections are encrypted.
	TLS TLSConfig `cfg:"tls"`
	// TrustedProxies are the address ranges allowed to set forwarding
	// headers, such as 10.0.0.0/8. Required with TLS off outside dev.
	TrustedProxies []netip.Prefix `cfg:"trusted-proxies"`
	// ProxyHeaders is the format of the forwarding headers that trusted
	// proxies write: x-forwarded (X-Forwarded-For, -Proto, -Host),
	// forwarded (RFC 7239) or none. Only one is read: a client must not
	// be able to pick the header its proxy leaves alone.
	ProxyHeaders string `cfg:"proxy-headers" default:"x-forwarded"`
	// ProxyProtocol expects a PROXY protocol header (v1 or v2) on every
	// connection, which must come from a trusted proxy.
	ProxyProtocol bool `cfg:"proxy-protocol"`
	// ReadHeaderTimeout bounds the reading of request headers (slowloris).
	ReadHeaderTimeout time.Duration `cfg:"read-header-timeout" default:"5s"`
	// ReadTimeout bounds the reading of a whole request.
	ReadTimeout time.Duration `cfg:"read-timeout" default:"30s"`
	// WriteTimeout bounds the writing of a response.
	WriteTimeout time.Duration `cfg:"write-timeout" default:"60s"`
	// IdleTimeout bounds keep-alive connections between requests.
	IdleTimeout time.Duration `cfg:"idle-timeout" default:"120s"`
	// MaxHeaderBytes bounds request headers.
	MaxHeaderBytes int `cfg:"max-header-bytes" default:"65536"`
}

// TLSConfig is the "server.tls" section.
type TLSConfig struct {
	// Mode is files or off. acme and local arrive in a later version.
	Mode string `cfg:"mode"`
	// CertFile and KeyFile are PEM files, for the files mode.
	CertFile string `cfg:"cert-file"`
	KeyFile  string `cfg:"key-file"`
	// ReloadInterval is how often, at most, the files are checked for a
	// new certificate (during TLS handshakes). 0 turns reloading off.
	ReloadInterval time.Duration `cfg:"reload-interval" default:"10s"`
}

// ManagementConfig is the "management" section: the port that serves
// /livez and /readyz, separate from application traffic.
type ManagementConfig struct {
	// Addr is host:port. The default listens on loopback only; set it to
	// :9090 for probes that come from outside the host, such as Kubernetes.
	Addr string `cfg:"addr" default:"localhost:9090"`
}

// Env carries the environment facts the server needs, so that nothing is
// read from the process implicitly.
type Env struct {
	// Dev reports whether the dev profile is active.
	Dev bool
	// Port is the value of the PORT environment variable, if any.
	Port string
}

// Server is one listening HTTP server.
type Server struct {
	name string
	addr string
	srv  *http.Server
	tls  bool
	log  *slog.Logger
	ln   net.Listener
	// proxied lists the PROXY protocol peers; nil when it is off.
	proxied []netip.Prefix
	// headerTimeout bounds the PROXY header.
	headerTimeout time.Duration
}

// New validates cfg and returns the application server for h.
func New(cfg Config, env Env, h http.Handler, log *slog.Logger) (*Server, error) {
	s := &Server{name: "app", log: log}
	var tlsConf *tls.Config
	switch cfg.TLS.Mode {
	case TLSFiles:
		if cfg.TLS.CertFile == "" || cfg.TLS.KeyFile == "" {
			return nil, errors.New("server: server.tls.mode files needs server.tls.cert-file and server.tls.key-file")
		}
		if cfg.TLS.ReloadInterval < 0 {
			return nil, errors.New("server: server.tls.reload-interval is negative")
		}
		certs, err := loadCertFiles(cfg.TLS.CertFile, cfg.TLS.KeyFile, cfg.TLS.ReloadInterval, log)
		if err != nil {
			return nil, err
		}
		tlsConf = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: certs.get}
		s.tls = true
	case TLSOff:
		if !env.Dev && len(cfg.TrustedProxies) == 0 {
			return nil, errors.New("server: server.tls.mode off outside the dev profile needs server.trusted-proxies, " +
				"the address ranges of the proxy that terminates TLS")
		}
	case "":
		if !env.Dev {
			return nil, errors.New("server: server.tls.mode is required: files, or off behind a TLS-terminating proxy")
		}
	default:
		return nil, fmt.Errorf("server: unknown server.tls.mode %q: use files or off", cfg.TLS.Mode)
	}

	if cfg.ProxyProtocol {
		if len(cfg.TrustedProxies) == 0 {
			return nil, errors.New("server: server.proxy-protocol needs server.trusted-proxies, the address ranges of the proxies")
		}
		s.proxied, s.headerTimeout = cfg.TrustedProxies, cfg.ReadHeaderTimeout
	}
	switch cfg.ProxyHeaders {
	case "", "x-forwarded", "forwarded", "none":
	default:
		return nil, fmt.Errorf("server: unknown server.proxy-headers %q: use x-forwarded, forwarded or none", cfg.ProxyHeaders)
	}

	s.addr = cfg.Addr
	if s.addr == "" {
		switch {
		case env.Port != "":
			s.addr = ":" + env.Port
		case cfg.TLS.Mode == "" && env.Dev:
			s.addr = "localhost:8080"
		case s.tls:
			s.addr = ":8443"
		default:
			s.addr = ":8080"
		}
	}
	if cfg.TLS.Mode == "" {
		if !loopback(s.addr) {
			return nil, fmt.Errorf("server: plain HTTP without server.tls.mode is limited to loopback addresses, not %q; "+
				"set server.tls.mode to off to serve it on the network", s.addr)
		}
		log.Warn("serving plain HTTP on loopback: no server.tls.mode under the dev profile", "addr", s.addr)
	}

	s.srv = &http.Server{
		Handler:           h,
		TLSConfig:         tlsConf,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		MaxHeaderBytes:    cfg.MaxHeaderBytes,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	if err := checkTimeouts(s.srv); err != nil {
		return nil, err
	}
	return s, nil
}

// NewManagement returns the management server for h. It never uses TLS:
// keep it on loopback or on a private network.
func NewManagement(cfg ManagementConfig, h http.Handler, log *slog.Logger) (*Server, error) {
	if cfg.Addr == "" {
		return nil, errors.New("server: management.addr is empty")
	}
	s := &Server{name: "management", addr: cfg.Addr, log: log, srv: &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}}
	return s, nil
}

func checkTimeouts(s *http.Server) error {
	if s.ReadHeaderTimeout <= 0 || s.ReadTimeout <= 0 || s.WriteTimeout <= 0 || s.IdleTimeout <= 0 {
		return errors.New("server: timeouts must be positive; an unbounded server is open to slow-client attacks")
	}
	if s.MaxHeaderBytes <= 0 {
		return errors.New("server: max-header-bytes must be positive")
	}
	return nil
}

// loopback reports whether addr only listens on a loopback interface.
func loopback(addr string) bool {
	if strings.HasPrefix(addr, "unix:") {
		return true
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// Listen opens the listening socket, so that an address already in use
// fails startup before serving begins.
func (s *Server) Listen() error {
	network, address := "tcp", s.addr
	if path, ok := strings.CutPrefix(s.addr, "unix:"); ok {
		network, address = "unix", path
	}
	ln, err := net.Listen(network, address)
	if err != nil {
		return fmt.Errorf("server: %s listen on %s: %w", s.name, s.addr, err)
	}
	if s.proxied != nil {
		if network != "tcp" {
			ln.Close()
			return fmt.Errorf("server: server.proxy-protocol needs a TCP address, not %s", s.addr)
		}
		ln = &proxyproto.Listener{Listener: ln, Trusted: s.proxied, Timeout: s.headerTimeout}
	}
	s.ln = ln
	return nil
}

// Addr returns the listening address, once [Server.Listen] succeeded.
func (s *Server) Addr() net.Addr { return s.ln.Addr() }

// TLS reports whether the server encrypts connections.
func (s *Server) TLS() bool { return s.tls }

// Serve serves until [Server.Shutdown]. It calls Listen first if needed and
// returns nil after a clean shutdown.
func (s *Server) Serve() error {
	if s.ln == nil {
		if err := s.Listen(); err != nil {
			return err
		}
	}
	s.log.Info("listening", "server", s.name, "addr", s.ln.Addr().String(), "tls", s.tls)
	var err error
	if s.tls {
		err = s.srv.ServeTLS(s.ln, "", "")
	} else {
		err = s.srv.Serve(s.ln)
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return fmt.Errorf("server: %s: %w", s.name, err)
}

// Shutdown stops accepting connections and waits for in-flight requests
// until ctx is done.
func (s *Server) Shutdown(ctx context.Context) error {
	err := s.srv.Shutdown(ctx)
	if s.ln != nil {
		_ = s.ln.Close() // in case Serve never ran; already closed otherwise
	}
	if err != nil {
		return fmt.Errorf("server: %s shutdown: %w", s.name, err)
	}
	return nil
}
