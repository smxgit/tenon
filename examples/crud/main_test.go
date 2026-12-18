package main

import (
	"context"
	"encoding/base32"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/config"
	"github.com/smxgit/tenon/security"
)

// start runs the example with its embedded configuration and the given
// profile, on random ports.
func start(t *testing.T, profile string, extraEnv ...string) (base string) {
	t.Helper()
	base, _ = startBoth(t, profile, extraEnv...)
	return base
}

// startBoth is start, which also returns the management base URL.
func startBoth(t *testing.T, profile string, extraEnv ...string) (base, mgmt string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	addrs := make(chan [2]string, 1)
	done := make(chan error, 1)
	go func() {
		done <- tenon.RunContext(ctx, wire,
			tenon.Embed(assets),
			tenon.WithConfig(config.Options{
				Env: append([]string{"TENON_PROFILE=" + profile,
					"TENON_DATASOURCE_URL=" + testDatabase(t), "TENON_DATA_MIGRATE_ON_START=true"}, extraEnv...),
				Args:       []string{"--server.addr=127.0.0.1:0", "--management.addr=127.0.0.1:0"},
				SecretDirs: []string{},
			}),
			tenon.WithLogOutput(io.Discard),
			tenon.OnListen(func(app, m net.Addr) { addrs <- [2]string{app.String(), m.String()} }),
		)
	}()
	select {
	case a := <-addrs:
		base, mgmt = "http://"+a[0], "http://"+a[1]
	case err := <-done:
		t.Fatalf("startup: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("shutdown: %v", err)
		}
	})
	return base, mgmt
}

// client is a browser: it keeps the session cookie and does not follow
// redirects.
type client struct {
	t    *testing.T
	base string
	http *http.Client
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: base, http: &http.Client{
		Jar: jar, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *client) call(method, path, contentType, body string) (*http.Response, string) {
	c.t.Helper()
	req, err := http.NewRequest(method, c.base+path, strings.NewReader(body))
	if err != nil {
		c.t.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func (c *client) form(path string, v url.Values) (*http.Response, string) {
	c.t.Helper()
	return c.call("POST", path, "application/x-www-form-urlencoded", v.Encode())
}

// signup creates an account and returns its logged-in client.
func signup(t *testing.T, base, email string) *client {
	t.Helper()
	c := newClient(t, base)
	resp, body := c.form("/signup", url.Values{"email": {email}, "password": {"correct horse battery"}})
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/" {
		t.Fatalf("signup = %d %s", resp.StatusCode, body)
	}
	return c
}

func TestAPICrud(t *testing.T) {
	c := signup(t, start(t, "dev"), "ada@example.com")
	call := func(t *testing.T, method, path, ct, body string) (*http.Response, string) {
		return c.call(method, path, ct, body)
	}
	base := "/api/notes"

	resp, body := call(t, "POST", base, "application/json", `{"title":"first","body":"hello"}`)
	if resp.StatusCode != 201 {
		t.Fatalf("create = %d %s", resp.StatusCode, body)
	}
	var n Note
	if err := json.Unmarshal([]byte(body), &n); err != nil || n.Title != "first" {
		t.Fatalf("created %q: %v", body, err)
	}
	id := n.ID.String()

	if resp, body := call(t, "GET", base+"/"+id, "", ""); resp.StatusCode != 200 || !strings.Contains(body, `"first"`) {
		t.Fatalf("get = %d %s", resp.StatusCode, body)
	}
	if resp, body := call(t, "PUT", base+"/"+id, "application/json", `{"title":"renamed","body":""}`); resp.StatusCode != 200 || !strings.Contains(body, "renamed") {
		t.Fatalf("update = %d %s", resp.StatusCode, body)
	}
	if resp, body := call(t, "POST", base, "application/json", `{"title":"  "}`); resp.StatusCode != 422 || !strings.Contains(body, `"field":"title"`) {
		t.Fatalf("invalid = %d %s", resp.StatusCode, body)
	}
	if resp, _ := call(t, "GET", base+"/not-a-uuid", "", ""); resp.StatusCode != 404 {
		t.Fatalf("bad id = %d", resp.StatusCode)
	}
	if resp, _ := call(t, "DELETE", base+"/"+id, "", ""); resp.StatusCode != 204 {
		t.Fatalf("delete = %d", resp.StatusCode)
	}
	if resp, body := call(t, "GET", base+"/"+id, "", ""); resp.StatusCode != 404 || resp.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("get deleted = %d %s", resp.StatusCode, body)
	}
}

func TestPages(t *testing.T) {
	c := signup(t, start(t, "dev"), "ada@example.com")
	call := func(t *testing.T, method, path, ct, body string) (*http.Response, string) {
		return c.call(method, path, ct, body)
	}
	base := ""
	form := url.Values{"title": {"<script>x</script>"}, "body": {"b"}}.Encode()

	resp, _ := call(t, "POST", base+"/notes", "application/x-www-form-urlencoded", form)
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "/" {
		t.Fatalf("create = %d %v", resp.StatusCode, resp.Header)
	}
	resp, body := call(t, "GET", base+"/", "", "")
	if resp.StatusCode != 200 || !strings.Contains(body, "&lt;script&gt;") || strings.Contains(body, "<script>x") {
		t.Fatalf("list = %d %s", resp.StatusCode, body)
	}
	if !strings.HasPrefix(body, "<!doctype html>") {
		t.Fatalf("full page expected: %s", body)
	}

	resp, body = call(t, "POST", base+"/notes", "application/x-www-form-urlencoded", "title=")
	if resp.StatusCode != 200 || !strings.Contains(body, "Title is required") {
		t.Fatalf("invalid form = %d %s", resp.StatusCode, body)
	}

	req, _ := http.NewRequest("POST", c.base+"/notes", strings.NewReader("title=evil"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	r, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-site post = %d, want 403", r.StatusCode)
	}
}

func TestProdProfile(t *testing.T) {
	// The prod configuration must start as is (TLS off behind proxies).
	base := start(t, "prod")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(base + "/api/notes")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("anonymous GET /api/notes = %d, want 401", resp.StatusCode)
	}
	resp, err = client.Get(base + "/login")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET /login = %d", resp.StatusCode)
	}
}

func TestLoginAndTOTP(t *testing.T) {
	base := start(t, "dev")
	anon := newClient(t, base)
	if resp, _ := anon.call("GET", "/", "", ""); resp.StatusCode != 401 {
		t.Fatalf("anonymous / = %d", resp.StatusCode)
	}

	ada := signup(t, base, "Ada@Example.com")
	if resp, body := ada.call("GET", "/", "", ""); resp.StatusCode != 200 || !strings.Contains(body, "ada@example.com") {
		t.Fatalf("/ after signup = %d", resp.StatusCode)
	}
	if resp, body := newClient(t, base).form("/signup", url.Values{"email": {"ada@example.com"}, "password": {"another long password"}}); !strings.Contains(body, "already registered") {
		t.Fatalf("duplicate signup = %d %s", resp.StatusCode, body)
	}

	// Enable TOTP: the page shows the key; the test is the authenticator app.
	_, body := ada.form("/account/totp", nil)
	m := regexp.MustCompile(`key <code>([A-Z2-7]+)</code>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no TOTP key in %s", body)
	}
	secret, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(m[1])
	totp := security.TOTP{Secret: secret}
	if _, body := ada.form("/account/totp/confirm", url.Values{"code": {"000000"}}); !strings.Contains(body, "Wrong code") {
		t.Fatal("wrong enrolment code accepted")
	}
	now := time.Now()
	if resp, _ := ada.form("/account/totp/confirm", url.Values{"code": {totp.Code(now)}}); resp.StatusCode != 303 {
		t.Fatalf("confirm = %d", resp.StatusCode)
	}
	if resp, _ := ada.form("/logout", nil); resp.StatusCode != 303 {
		t.Fatalf("logout = %d", resp.StatusCode)
	}
	if resp, _ := ada.call("GET", "/", "", ""); resp.StatusCode != 401 {
		t.Fatal("still logged in after logout")
	}

	// Password, then code.
	if _, body := ada.form("/login", url.Values{"email": {"ada@example.com"}, "password": {"wrong password!!"}}); !strings.Contains(body, "invalid login or password") {
		t.Fatalf("wrong password: %s", body)
	}
	resp, _ := ada.form("/login", url.Values{"email": {"ada@example.com"}, "password": {"correct horse battery"}})
	if resp.Header.Get("Location") != "/login/totp" {
		t.Fatalf("login = %d %v", resp.StatusCode, resp.Header)
	}
	if resp, _ := ada.call("GET", "/", "", ""); resp.StatusCode != 401 {
		t.Fatal("logged in before the second factor")
	}
	// The code used at enrolment cannot be replayed.
	if _, body := ada.form("/login/totp", url.Values{"code": {totp.Code(now)}}); !strings.Contains(body, "Wrong code") {
		t.Fatal("enrolment code replayed")
	}
	next := totp.Code(now.Add(30 * time.Second))
	if resp, body := ada.form("/login/totp", url.Values{"code": {next}}); resp.StatusCode != 303 || resp.Header.Get("Location") != "/" {
		t.Fatalf("totp = %d %s", resp.StatusCode, body)
	}
	if resp, _ := ada.call("GET", "/account", "", ""); resp.StatusCode != 200 {
		t.Fatalf("/account = %d", resp.StatusCode)
	}

	// A second factor page without a pending login goes back to login.
	if resp, _ := newClient(t, base).call("GET", "/login/totp", "", ""); resp.Header.Get("Location") != "/login" {
		t.Fatalf("/login/totp alone = %v", resp.Header)
	}
}
