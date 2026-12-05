package security

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/smxgit/tenon/web"
)

func TestLimiter(t *testing.T) {
	c := &clock{time.Unix(0, 0)}
	l := NewLimiter(2, time.Second, 8*time.Second, time.Minute)
	l.now = c.now
	var waits []time.Duration
	for range 7 {
		l.Fail("k")
		waits = append(waits, l.Wait("k"))
	}
	want := []time.Duration{0, 0, time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 8 * time.Second}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits = %v, want %v", waits, want)
		}
	}
	c.t = c.t.Add(30 * time.Second)
	if l.Wait("k") != 0 {
		t.Fatal("block outlived its delay")
	}
	l.Fail("k") // still within the window: the count goes on
	if l.Wait("k") != 8*time.Second {
		t.Fatalf("count reset too early: %v", l.Wait("k"))
	}
	c.t = c.t.Add(2 * time.Minute)
	l.Fail("k")
	if l.Wait("k") != 0 {
		t.Fatal("count not forgotten after the window")
	}
	l.Reset("k")
	if len(l.entries) != 0 {
		t.Fatal("Reset kept the entry")
	}
}

func TestAddrKey(t *testing.T) {
	for in, want := range map[string]string{
		"198.51.100.7":         "addr:198.51.100.7",
		"::ffff:198.51.100.7":  "addr:198.51.100.7",
		"2001:db8:1:2:3:4:5:6": "addr:2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1": "addr:2001:db8:1:2::/64",
	} {
		if got := AddrKey(netip.MustParseAddr(in)); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	if AddrKey(netip.Addr{}) != "addr:unknown" {
		t.Error("invalid address")
	}
}

// accounts is an in-memory Accounts with a PasswordUpdater.
type accounts struct {
	byLogin map[string]Account
	updated map[string]string
}

func (a *accounts) Account(_ context.Context, login string) (Account, error) {
	acc, ok := a.byLogin[login]
	if !ok {
		return Account{}, ErrNoAccount
	}
	return acc, nil
}

func (a *accounts) UpdatePasswordHash(_ context.Context, id, hash string) error {
	a.updated[id] = hash
	return nil
}

// countingHasher counts Verify calls.
type countingHasher struct {
	PBKDF2
	verifies atomic.Int32
}

func (h *countingHasher) Verify(p, e string) (bool, bool, error) {
	h.verifies.Add(1)
	return h.PBKDF2.Verify(p, e)
}

func authRig(t *testing.T) (*web.Router, *accounts, *countingHasher) {
	t.Helper()
	weak, _ := PBKDF2{Iterations: 500}.Hash("ada-secret")
	strong, _ := fast.Hash("root-secret")
	accts := &accounts{
		byLogin: map[string]Account{
			"ada":  {ID: "1", PasswordHash: weak},
			"root": {ID: "2", PasswordHash: strong, Roles: []string{"admin"}},
		},
		updated: map[string]string{},
	}
	hasher := &countingHasher{PBKDF2: fast}
	auth := NewAuth(AuthOptions{Accounts: accts, Hasher: hasher})

	r := web.NewRouter(web.RouterOptions{})
	sessions, _ := Sessions(SessionOptions{SessionConfig: SessionConfig{IdleTimeout: time.Hour, AbsoluteTimeout: time.Hour}})
	proxies, _ := web.ProxyHeaders(nil, "none")
	r.Use(proxies, sessions)
	r.Access(web.Public())
	r.POST("/login", func(ctx context.Context, in loginInput) (User, error) { return auth.Login(ctx, in.Login, in.Password) })
	r.POST("/logout", func(ctx context.Context, _ web.NoInput) (web.NoContent, error) {
		Logout(ctx)
		return web.NoContent{}, nil
	})
	r.GET("/me", func(ctx context.Context, _ web.NoInput) (User, error) { u, _ := CurrentUser(ctx); return u, nil }, LoggedIn())
	r.GET("/admin", func(context.Context, web.NoInput) (string, error) { return "secret", nil }, Role("admin"))
	return r, accts, hasher
}

// loginInput binds login and password from the query, for the tests.
type loginInput struct{ Login, Password string }

func (in *loginInput) Bind(r *http.Request) error {
	in.Login, in.Password = r.URL.Query().Get("login"), r.URL.Query().Get("password")
	return nil
}

type client struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
}

func (c *client) do(method, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://app.example"+path, nil)
	r.RemoteAddr = "198.51.100.7:1234"
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, r)
	for _, ck := range rec.Result().Cookies() {
		if ck.Name == "__Host-session" {
			if ck.MaxAge < 0 {
				c.cookie = nil
			} else {
				c.cookie = ck
			}
		}
	}
	return rec
}

func TestLoginFlow(t *testing.T) {
	r, accts, _ := authRig(t)
	c := &client{t: t, h: r}

	if rec := c.do("GET", "/me"); rec.Code != 401 {
		t.Fatalf("anonymous /me = %d", rec.Code)
	}
	// A session that existed before login gets a new token (fixation).
	c.do("POST", "/login?login=ada&password=wrong")
	before := c.cookie
	if rec := c.do("POST", "/login?login=ada&password=ada-secret"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"id":"1"`) {
		t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
	}
	if c.cookie == nil || before != nil && before.Value == c.cookie.Value {
		t.Fatal("session token not renewed at login")
	}
	if rec := c.do("GET", "/me"); rec.Code != 200 {
		t.Fatalf("/me = %d", rec.Code)
	}
	if rec := c.do("GET", "/admin"); rec.Code != 403 {
		t.Fatalf("/admin as ada = %d", rec.Code)
	}
	if accts.updated["1"] == "" || !strings.Contains(accts.updated["1"], "i=1000,") {
		t.Fatalf("weak hash not upgraded: %q", accts.updated["1"])
	}
	if rec := c.do("POST", "/logout"); rec.Code != 204 || c.cookie != nil {
		t.Fatalf("logout = %d, cookie %v", rec.Code, c.cookie)
	}

	admin := &client{t: t, h: r}
	admin.do("POST", "/login?login=root&password=root-secret")
	if rec := admin.do("GET", "/admin"); rec.Code != 200 {
		t.Fatalf("/admin as root = %d", rec.Code)
	}
}

func TestUnknownAccountAnswersTheSame(t *testing.T) {
	r, _, hasher := authRig(t)
	c := &client{t: t, h: r}
	known := c.do("POST", "/login?login=ada&password=nope")
	n := hasher.verifies.Load()
	unknown := c.do("POST", "/login?login=nobody&password=nope")
	if known.Code != 401 || unknown.Code != 401 {
		t.Fatalf("codes %d %d", known.Code, unknown.Code)
	}
	if known.Body.String() != unknown.Body.String() {
		t.Fatalf("bodies differ:\n%s\n%s", known.Body.String(), unknown.Body.String())
	}
	if hasher.verifies.Load() != n+1 {
		t.Fatal("unknown account skipped the password hash")
	}
}

func TestLoginRateLimit(t *testing.T) {
	r, _, _ := authRig(t)
	c := &client{t: t, h: r}
	for range 5 {
		if rec := c.do("POST", "/login?login=ada&password=nope"); rec.Code != 401 {
			t.Fatalf("early failure = %d", rec.Code)
		}
	}
	c.do("POST", "/login?login=ada&password=nope") // sixth: now blocked
	rec := c.do("POST", "/login?login=ada&password=ada-secret")
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("blocked login = %d %v", rec.Code, rec.Header())
	}
	// Other accounts from the same address are not blocked yet.
	if rec := c.do("POST", "/login?login=root&password=root-secret"); rec.Code != 200 {
		t.Fatalf("other account = %d", rec.Code)
	}
}

// TestUserJSON checks the hand-written User codec against json/v2.
func TestUserJSON(t *testing.T) {
	for _, u := range []User{{}, {ID: "a<b", Roles: []string{"admin", "x"}}, {ID: "z", Roles: []string{}}} {
		got, err := web.Marshal(&u)
		if err != nil {
			t.Fatal(err)
		}
		want, _ := json.Marshal(u)
		if string(got) != string(want) {
			t.Errorf("Marshal = %s, want %s", got, want)
		}
		var back, wantBack User
		if err := web.Unmarshal(got, &back); err != nil {
			t.Fatal(err)
		}
		_ = json.Unmarshal(got, &wantBack)
		if fmt.Sprint(back) != fmt.Sprint(wantBack) {
			t.Errorf("Unmarshal = %v, want %v", back, wantBack)
		}
	}
}
