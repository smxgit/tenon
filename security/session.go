package security

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/smxgit/tenon/web"
	"github.com/smxgit/tenon/web/jsonc"
)

// SessionStore keeps session records. Keys are SHA-256 digests of the
// tokens, never the tokens themselves: reading the store gives no usable
// cookie. Records are opaque bytes; a store only has to honour expires.
type SessionStore interface {
	// Get returns the record of key, or ErrNoSession.
	Get(ctx context.Context, key string) ([]byte, error)
	// Set stores the record until expires.
	Set(ctx context.Context, key string, record []byte, expires time.Time) error
	// Delete removes key; a missing key is not an error.
	Delete(ctx context.Context, key string) error
}

// ErrNoSession is returned by a SessionStore for an unknown or expired key.
var ErrNoSession = errors.New("security: no such session")

// SessionConfig is the security.session section of the configuration.
type SessionConfig struct {
	// IdleTimeout ends a session not used for this long.
	IdleTimeout time.Duration `cfg:"idle-timeout" default:"2h"`
	// AbsoluteTimeout ends a session this long after it began, used or not.
	AbsoluteTimeout time.Duration `cfg:"absolute-timeout" default:"168h"`
}

// SessionOptions configures [Sessions].
type SessionOptions struct {
	SessionConfig
	// Store keeps the records; nil means a [MemoryStore], which suits a
	// single instance only.
	Store SessionStore
	// Insecure drops the Secure flag and the __Host- prefix, for plain
	// HTTP during development only.
	Insecure bool
	// Log receives store failures.
	Log *slog.Logger
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// maxRecord bounds a session record.
const maxRecord = 64 << 10

type sessionKey struct{}

// Sessions returns the middleware that gives every request a [Session],
// read with SessionOf(ctx). Nothing is stored and no cookie is sent until
// a session is written to.
func Sessions(o SessionOptions) (func(http.Handler) http.Handler, error) {
	if o.IdleTimeout <= 0 || o.AbsoluteTimeout <= 0 {
		return nil, errors.New("security.session: idle-timeout and absolute-timeout must be positive")
	}
	if o.IdleTimeout > o.AbsoluteTimeout {
		return nil, errors.New("security.session: idle-timeout is longer than absolute-timeout")
	}
	m := &sessions{opts: o, cookie: "__Host-session"}
	if o.Insecure {
		m.cookie = "session"
	}
	if m.opts.Store == nil {
		m.opts.Store = NewMemoryStore()
	}
	if m.opts.Log == nil {
		m.opts.Log = slog.Default()
	}
	if m.opts.Now == nil {
		m.opts.Now = time.Now
	}
	return m.middleware, nil
}

type sessions struct {
	opts   SessionOptions
	cookie string
}

// record is the stored form of a session.
type record struct {
	Values  map[string]string `json:"v"`
	Created int64             `json:"c"`
	Seen    int64             `json:"s"`
}

// marshal encodes the record as json.Marshal would, without reflection:
// it is written on every request that changes the session.
func (r *record) marshal() ([]byte, error) {
	var buf bytes.Buffer
	enc := jsontext.NewEncoder(&buf, json.Deterministic(true))
	err := errors.Join(enc.WriteToken(jsontext.BeginObject), enc.WriteToken(jsontext.String("v")))
	if err != nil {
		return nil, err
	}
	keys := slices.Sorted(maps.Keys(r.Values))
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return nil, err
	}
	for _, k := range keys {
		if err := errors.Join(enc.WriteToken(jsontext.String(k)), enc.WriteToken(jsontext.String(r.Values[k]))); err != nil {
			return nil, err
		}
	}
	err = errors.Join(enc.WriteToken(jsontext.EndObject),
		enc.WriteToken(jsontext.String("c")), enc.WriteToken(jsontext.Int(r.Created)),
		enc.WriteToken(jsontext.String("s")), enc.WriteToken(jsontext.Int(r.Seen)),
		enc.WriteToken(jsontext.EndObject))
	if err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// unmarshal decodes a record written by marshal, without reflection.
func (r *record) unmarshal(b []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(b))
	if _, err := jsonc.BeginObject(dec, "record"); err != nil {
		return err
	}
	for {
		more, err := jsonc.More(dec)
		if err != nil || !more {
			return err
		}
		name, err := jsonc.Name(dec)
		if err != nil {
			return err
		}
		switch name {
		case "v":
			if ok, err := jsonc.BeginObject(dec, "map[string]string"); err != nil || !ok {
				if err != nil {
					return err
				}
				continue
			}
			r.Values = map[string]string{}
			for {
				more, err := jsonc.More(dec)
				if err != nil {
					return err
				}
				if !more {
					break
				}
				k, err := jsonc.Name(dec)
				if err != nil {
					return err
				}
				if r.Values[k], err = jsonc.ReadString(dec, "string"); err != nil {
					return err
				}
			}
		case "c":
			if r.Created, err = jsonc.ReadInt(dec, 64, "int64"); err != nil {
				return err
			}
		case "s":
			if r.Seen, err = jsonc.ReadInt(dec, 64, "int64"); err != nil {
				return err
			}
		default:
			if err := dec.SkipValue(); err != nil {
				return err
			}
		}
	}
}

// Session is the session of a request. Its methods are safe for concurrent
// use within the request.
type Session struct {
	m       *sessions
	mu      sync.Mutex
	values  map[string]string
	created time.Time
	seen    time.Time
	token   string // empty until the session exists in the store
	loaded  bool
	dirty   bool
	renew   bool
	destroy bool
	done    bool
}

// SessionOf returns the session of the request behind ctx. It panics
// outside the Sessions middleware, which tenon.App always installs.
func SessionOf(ctx context.Context) *Session {
	s, _ := ctx.Value(sessionKey{}).(*Session)
	if s == nil {
		panic("security: SessionOf called outside the Sessions middleware")
	}
	return s
}

// Get returns the value of key.
func (s *Session) Get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.values[key]
	return v, ok
}

// Set stores value under key.
func (s *Session) Set(key, value string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.values == nil {
		s.values = map[string]string{}
	}
	s.values[key] = value
	s.dirty = true
}

// Delete removes key.
func (s *Session) Delete(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.values[key]; ok {
		delete(s.values, key)
		s.dirty = true
	}
}

// Renew gives the session a new token and keeps its values. Call it when
// privileges change, at login above all, so that a token planted before
// login (session fixation) is worthless after it.
func (s *Session) Renew() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.renew, s.dirty = true, true
}

// Destroy ends the session: the record is deleted and the cookie removed.
func (s *Session) Destroy() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.destroy = true
	s.values = nil
}

// GetValue decodes the JSON value of key into a T, without reflection
// when T has a codec ([web.RegisterJSON]).
func GetValue[T any](s *Session, key string) (T, bool) {
	var v T
	raw, ok := s.Get(key)
	if !ok || web.Unmarshal([]byte(raw), &v) != nil {
		return v, false
	}
	return v, true
}

// SetValue stores v under key as JSON, see [GetValue].
func SetValue[T any](s *Session, key string, v T) error {
	b, err := web.Marshal(&v)
	if err != nil {
		return fmt.Errorf("security: session value %q: %w", key, err)
	}
	s.Set(key, string(b))
	return nil
}

func (m *sessions) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := &Session{m: m}
		if c, err := r.Cookie(m.cookie); err == nil && validToken(c.Value) {
			m.load(r.Context(), s, c.Value)
		}
		sw := &sessionWriter{ResponseWriter: w, s: s, ctx: r.Context()}
		next.ServeHTTP(sw, r.WithContext(context.WithValue(r.Context(), sessionKey{}, s)))
		sw.commit()
	})
}

// validToken accepts the 43 characters of 32 bytes in unpadded base64url.
func validToken(t string) bool {
	if len(t) != 43 {
		return false
	}
	_, err := base64.RawURLEncoding.DecodeString(t)
	return err == nil
}

func storeKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (m *sessions) load(ctx context.Context, s *Session, token string) {
	raw, err := m.opts.Store.Get(ctx, storeKey(token))
	if err != nil {
		if !errors.Is(err, ErrNoSession) {
			m.opts.Log.ErrorContext(ctx, "session store", "error", err.Error())
		}
		return
	}
	var rec record
	if err := rec.unmarshal(raw); err != nil {
		m.opts.Log.ErrorContext(ctx, "session record unreadable", "error", err.Error())
		return
	}
	now := m.opts.Now()
	created, seen := time.Unix(rec.Created, 0), time.Unix(rec.Seen, 0)
	if now.Sub(seen) >= m.opts.IdleTimeout || now.Sub(created) >= m.opts.AbsoluteTimeout {
		_ = m.opts.Store.Delete(ctx, storeKey(token))
		return
	}
	s.values, s.created, s.seen, s.token, s.loaded = rec.Values, created, seen, token, true
}

// sessionWriter saves the session and sets the cookie just before the
// response header goes out.
type sessionWriter struct {
	http.ResponseWriter
	s   *Session
	ctx context.Context
}

func (w *sessionWriter) WriteHeader(code int) {
	w.commit()
	w.ResponseWriter.WriteHeader(code)
}

func (w *sessionWriter) Write(b []byte) (int, error) {
	w.commit()
	return w.ResponseWriter.Write(b)
}

// Flush supports streaming handlers.
func (w *sessionWriter) Flush() {
	w.commit()
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the connection.
func (w *sessionWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// CommitHeader saves the session and sets its cookie now, for a writer
// above that decides on the headers before sending them, such as that of
// web.ETag.
func (w *sessionWriter) CommitHeader() { w.commit() }

func (w *sessionWriter) commit() {
	s := w.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done {
		return
	}
	s.done = true
	m := s.m
	store := m.opts.Store
	now := m.opts.Now()
	if s.destroy {
		if s.token != "" {
			if err := store.Delete(w.ctx, storeKey(s.token)); err != nil {
				m.opts.Log.ErrorContext(w.ctx, "session store", "error", err.Error())
			}
		}
		if s.loaded {
			w.setCookie("", -1)
		}
		return
	}
	// Refresh the idle deadline at most once a minute per session.
	touch := s.loaded && now.Sub(s.seen) >= min(time.Minute, m.opts.IdleTimeout/2)
	if !s.dirty && !touch {
		return
	}
	newToken := s.token == "" || s.renew
	if newToken {
		if s.token != "" {
			_ = store.Delete(w.ctx, storeKey(s.token))
		}
		if !s.loaded {
			s.created = now
		}
		s.token = newSessionToken()
	}
	s.seen = now
	rec, err := (&record{Values: s.values, Created: s.created.Unix(), Seen: now.Unix()}).marshal()
	if err == nil && len(rec) > maxRecord {
		err = fmt.Errorf("record of %d bytes is over %d", len(rec), maxRecord)
	}
	if err == nil {
		expires := now.Add(m.opts.IdleTimeout)
		if end := s.created.Add(m.opts.AbsoluteTimeout); end.Before(expires) {
			expires = end
		}
		err = store.Set(w.ctx, storeKey(s.token), rec, expires)
	}
	if err != nil {
		m.opts.Log.ErrorContext(w.ctx, "session not saved", "error", err.Error())
		return
	}
	if newToken {
		w.setCookie(s.token, int(s.created.Add(m.opts.AbsoluteTimeout).Sub(now)/time.Second))
	}
}

func (w *sessionWriter) setCookie(value string, maxAge int) {
	http.SetCookie(w.ResponseWriter, &http.Cookie{
		Name:     w.s.m.cookie,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   !w.s.m.opts.Insecure,
		SameSite: http.SameSiteLaxMode,
	})
	// A response that sets a session cookie must not be cached.
	w.ResponseWriter.Header().Set("Cache-Control", "no-store")
}

func newSessionToken() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

// MemoryStore is a SessionStore in process memory: sessions are lost on
// restart and not shared between instances.
type MemoryStore struct {
	mu      sync.Mutex
	records map[string]memoryRecord
	writes  int
	now     func() time.Time
}

type memoryRecord struct {
	data    []byte
	expires time.Time
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{records: map[string]memoryRecord{}, now: time.Now}
}

// Get returns the record of key.
func (s *MemoryStore) Get(_ context.Context, key string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.records[key]
	if !ok || !s.now().Before(r.expires) {
		return nil, ErrNoSession
	}
	return r.data, nil
}

// Set stores a record; every 1024 writes, expired records are dropped.
func (s *MemoryStore) Set(_ context.Context, key string, data []byte, expires time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records[key] = memoryRecord{data: data, expires: expires}
	s.writes++
	if s.writes%1024 == 0 {
		now := s.now()
		for k, r := range s.records {
			if !now.Before(r.expires) {
				delete(s.records, k)
			}
		}
	}
	return nil
}

// Delete removes key.
func (s *MemoryStore) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.records, key)
	return nil
}

// Len returns the number of records, expired ones included.
func (s *MemoryStore) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.records)
}
