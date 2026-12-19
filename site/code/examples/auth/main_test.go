package main

import (
	"encoding/base32"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/security"
	"github.com/smxgit/tenon/site/code/sitetest"
)

const js = "application/json"

func start(t *testing.T) *sitetest.App {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app
}

// client is a browser for JSON: it keeps the session cookie.
type client struct {
	t    *testing.T
	b    *sitetest.Browser
	base string
}

func (c client) post(path, body string) sitetest.Result {
	return c.b.Send(c.t, "POST", c.base+path, js, body)
}

func (c client) get(path string) sitetest.Result {
	return c.b.Send(c.t, "GET", c.base+path, "", "")
}

func login(t *testing.T, base string) client {
	c := client{t, sitetest.NewBrowser(t), base}
	if r := c.post("/api/login", `{"login":"ada@example.com","password":"correct horse battery"}`); r.Status != 200 || !strings.Contains(r.Body, `"next":"done"`) {
		t.Fatalf("login = %d %s", r.Status, r.Body)
	}
	return c
}

// A wrong password and an unknown account get the same answer.
func TestLoginFailuresLookAlike(t *testing.T) {
	base := start(t).URL
	c := client{t, sitetest.NewBrowser(t), base}
	wrong := c.post("/api/login", `{"login":"ada@example.com","password":"wrong"}`)
	unknown := c.post("/api/login", `{"login":"bob@example.com","password":"wrong"}`)
	if wrong.Status != 401 || unknown.Status != 401 || problem(wrong.Body) != problem(unknown.Body) {
		t.Errorf("wrong password: %d %s\nunknown account: %d %s", wrong.Status, wrong.Body, unknown.Status, unknown.Body)
	}
	if !strings.Contains(wrong.Body, "invalid login or password") {
		t.Errorf("body = %s", wrong.Body)
	}
}

// problem drops the request id, which differs between two answers.
func problem(body string) string {
	var m map[string]any
	json.Unmarshal([]byte(body), &m)
	delete(m, "request_id")
	b, _ := json.Marshal(m)
	return string(b)
}

// After five failures for an account, the next ones wait: 429 with
// Retry-After, even with the right password.
func TestLoginThrottled(t *testing.T) {
	c := client{t, sitetest.NewBrowser(t), start(t).URL}
	var codes []int
	for range 7 {
		codes = append(codes, c.post("/api/login", `{"login":"ada@example.com","password":"wrong"}`).Status)
	}
	r := c.post("/api/login", `{"login":"ada@example.com","password":"correct horse battery"}`)
	if want := []int{401, 401, 401, 401, 401, 401, 429}; !equal(codes, want) || r.Status != 429 || r.Header.Get("Retry-After") == "" {
		t.Errorf("statuses %v, want %v; right password then: %d Retry-After %q", codes, want, r.Status, r.Header.Get("Retry-After"))
	}
}

func equal(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The login works, the session knows the user, and logout ends it.
func TestLoginLogout(t *testing.T) {
	base := start(t).URL
	anon := client{t, sitetest.NewBrowser(t), base}
	if r := anon.get("/api/me"); r.Status != 401 {
		t.Errorf("anonymous /api/me = %d", r.Status)
	}
	c := login(t, base)
	if r := c.get("/api/me"); r.Status != 200 || !strings.Contains(r.Body, `"id":"1"`) {
		t.Errorf("/api/me = %d %s", r.Status, r.Body)
	}
	c.post("/api/logout", "")
	if r := c.get("/api/me"); r.Status != 401 {
		t.Errorf("after logout /api/me = %d", r.Status)
	}
}

// A hash made with weaker settings is replaced at the next login.
func TestHashUpgraded(t *testing.T) {
	accounts := newAccounts()
	before := accounts.byLogin["ada@example.com"].PasswordHash
	auth := security.NewAuth(security.AuthOptions{Accounts: accounts})
	if _, err := auth.Check(t.Context(), "ada@example.com", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	after := accounts.byLogin["ada@example.com"].PasswordHash
	if after == before || !strings.Contains(after, "i=600000") {
		t.Errorf("hash before %s\nafter %s", before, after)
	}
}

// With a second factor, the password alone does not log in; the code
// does, once.
func TestTOTP(t *testing.T) {
	base := start(t).URL
	c := login(t, base)
	r := c.post("/api/totp", "")
	var e Enrolment
	json.Unmarshal([]byte(r.Body), &e)
	u, err := url.Parse(e.URI)
	if err != nil || u.Scheme != "otpauth" || u.Host != "totp" || u.Query().Get("issuer") != "Shop" {
		t.Fatalf("enrol = %d %s", r.Status, r.Body)
	}
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(u.Query().Get("secret"))
	if err != nil {
		t.Fatal(err)
	}
	c.post("/api/logout", "")

	c2 := client{t, sitetest.NewBrowser(t), base}
	if r := c2.post("/api/login", `{"login":"ada@example.com","password":"correct horse battery"}`); !strings.Contains(r.Body, `"next":"totp"`) {
		t.Fatalf("login = %s", r.Body)
	}
	if r := c2.get("/api/me"); r.Status != 401 {
		t.Errorf("password alone: /api/me = %d", r.Status)
	}
	if r := c2.post("/api/login/totp", `{"code":"000000"}`); r.Status != 401 {
		t.Errorf("wrong code = %d %s", r.Status, r.Body)
	}
	code := security.TOTP{Secret: secret}.Code(time.Now())
	if r := c2.post("/api/login/totp", `{"code":"`+code+`"}`); r.Status != 200 {
		t.Fatalf("code = %d %s", r.Status, r.Body)
	}
	if r := c2.get("/api/me"); r.Status != 200 {
		t.Errorf("after the code: /api/me = %d", r.Status)
	}

	// The same code again, on another login, is refused.
	c3 := client{t, sitetest.NewBrowser(t), base}
	c3.post("/api/login", `{"login":"ada@example.com","password":"correct horse battery"}`)
	if r := c3.post("/api/login/totp", `{"code":"`+code+`"}`); r.Status != 401 {
		t.Errorf("replayed code = %d %s", r.Status, r.Body)
	}
}

// The passkey options name the site and carry a fresh challenge.
func TestPasskeyOptions(t *testing.T) {
	c := login(t, start(t).URL)
	r := c.post("/api/passkeys/options", "")
	var o struct {
		Challenge string `json:"challenge"`
		RP        struct {
			ID string `json:"id"`
		} `json:"rp"`
		User struct {
			Name string `json:"name"`
		} `json:"user"`
		Attestation string `json:"attestation"`
	}
	if err := json.Unmarshal([]byte(r.Body), &o); err != nil || r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	if o.RP.ID != "localhost" || len(o.Challenge) < 20 || o.User.Name != "ada@example.com" || o.Attestation != "none" {
		t.Errorf("options = %s", r.Body)
	}
}
