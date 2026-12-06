package devui

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// App is the dev API of the running instance. Paths are relative to
// /_tenon/api/, such as "routes".
type App interface {
	// Get returns the body of GET path.
	Get(ctx context.Context, path string) ([]byte, error)
	// Post returns the body of POST path.
	Post(ctx context.Context, path string) ([]byte, error)
}

// StatusError is an answer of the dev API other than 200.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string { return fmt.Sprintf("dev API: %d %s", e.Code, e.Body) }

// SocketApp reads the dev API over HTTP on the unix socket that socket
// returns, the management socket of the current instance. Each call has
// two seconds; a long one such as applying migrations, thirty.
func SocketApp(socket func() string) App {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		s := socket()
		if s == "" {
			return nil, fmt.Errorf("no instance is running")
		}
		var d net.Dialer
		return d.DialContext(ctx, "unix", s)
	}, DisableKeepAlives: true}
	return socketApp{&http.Client{Transport: tr}}
}

type socketApp struct{ c *http.Client }

func (s socketApp) Get(ctx context.Context, path string) ([]byte, error) {
	return s.do(ctx, http.MethodGet, path, 2*time.Second)
}

func (s socketApp) Post(ctx context.Context, path string) ([]byte, error) {
	return s.do(ctx, http.MethodPost, path, 30*time.Second)
}

func (s socketApp) do(ctx context.Context, method, path string, limit time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, "http://app/_tenon/api/"+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &StatusError{Code: resp.StatusCode, Body: string(b)}
	}
	return b, nil
}

// cache keeps the last good answer of each path, so that pages still show
// something while the application is down.
type cache struct {
	app  App
	mu   sync.Mutex
	last map[string]entry
}

type entry struct {
	body []byte
	at   time.Time
}

// fetched is an answer of the dev API, maybe an old one.
type fetched struct {
	Body  []byte
	At    time.Time
	Stale bool  // the application did not answer; Body is the last answer
	Err   error // the error, when there is no answer at all
}

// get asks the application; when it cannot answer, it falls back on the
// last answer. A StatusError is an answer: it is not replaced.
func (c *cache) get(ctx context.Context, path string) fetched {
	b, err := c.app.Get(ctx, path)
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		c.last[path] = entry{b, time.Now()}
		return fetched{Body: b, At: time.Now()}
	}
	if _, ok := err.(*StatusError); ok {
		return fetched{Err: err}
	}
	if e, ok := c.last[path]; ok {
		return fetched{Body: e.body, At: e.at, Stale: true}
	}
	return fetched{Err: err, Stale: true}
}
