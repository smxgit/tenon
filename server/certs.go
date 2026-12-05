package server

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// certFiles serves a certificate read from files and reloads it when the
// files change, so that a renewal by another tool (cert-manager, certbot,
// a mounted Secret) needs no restart. The check runs during handshakes, at
// most once per interval: no goroutine to manage.
type certFiles struct {
	certFile, keyFile string
	interval          time.Duration
	log               *slog.Logger

	current atomic.Pointer[tls.Certificate]
	mu      sync.Mutex // held during a check
	checked time.Time
	pem     [2][]byte // contents of the loaded files
}

func loadCertFiles(certFile, keyFile string, interval time.Duration, log *slog.Logger) (*certFiles, error) {
	c := &certFiles{certFile: certFile, keyFile: keyFile, interval: interval, log: log}
	files, err := c.read()
	if err != nil {
		return nil, err
	}
	if err := c.load(files); err != nil {
		return nil, err
	}
	c.checked = time.Now()
	return c, nil
}

// read returns the contents of both files. Comparing contents, not
// modification times, catches every replacement, whatever the file system.
func (c *certFiles) read() ([2][]byte, error) {
	var out [2][]byte
	for i, name := range []string{c.certFile, c.keyFile} {
		b, err := os.ReadFile(name)
		if err != nil {
			return out, fmt.Errorf("server: TLS file: %w", err)
		}
		out[i] = b
	}
	return out, nil
}

func (c *certFiles) load(files [2][]byte) error {
	cert, err := tls.X509KeyPair(files[0], files[1])
	if err != nil {
		return fmt.Errorf("server: load TLS certificate %s: %w", c.certFile, err)
	}
	c.current.Store(&cert)
	c.pem = files
	return nil
}

// get is tls.Config.GetCertificate.
func (c *certFiles) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	if c.interval > 0 && c.mu.TryLock() { // another handshake may be checking
		if time.Since(c.checked) >= c.interval {
			c.checked = time.Now()
			c.reload()
		}
		c.mu.Unlock()
	}
	return c.current.Load(), nil
}

// reload loads the files again if they changed. A half-written pair fails
// to load: the old certificate stays until the next check.
func (c *certFiles) reload() {
	files, err := c.read()
	if err != nil {
		c.log.Error("TLS certificate check failed; keeping the current one", "error", err.Error())
		return
	}
	if bytes.Equal(files[0], c.pem[0]) && bytes.Equal(files[1], c.pem[1]) {
		return
	}
	if err := c.load(files); err != nil {
		c.log.Error("TLS certificate changed but does not load; keeping the current one", "error", err.Error())
		return
	}
	c.log.Info("TLS certificate reloaded", "cert-file", c.certFile)
}
