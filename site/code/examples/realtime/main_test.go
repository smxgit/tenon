package main

import (
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/site/code/sitetest"
)

func start(t *testing.T) string {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL
}

func as(t *testing.T, base, id string, staff bool) *sitetest.Browser {
	b := sitetest.NewBrowser(t)
	body := `{"id":"` + id + `","staff":false}`
	if staff {
		body = `{"id":"` + id + `","staff":true}`
	}
	if r := b.Send(t, "POST", base+"/demo-login", "application/json", body); r.Status != 204 {
		t.Fatalf("demo login = %d", r.Status)
	}
	return b
}

// collect reads lines from a stream until want is seen or the time is up.
func collect(lines <-chan string, want string, d time.Duration) (string, bool) {
	var all []string
	timeout := time.After(d)
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				return strings.Join(all, "\n"), false
			}
			all = append(all, l)
			if strings.Contains(l, want) {
				return strings.Join(all, "\n"), true
			}
		case <-timeout:
			return strings.Join(all, "\n"), false
		}
	}
}

// Ada gets the signal and her notice; Bob gets the signal only.
func TestTopics(t *testing.T) {
	base := start(t)
	ada, bob := as(t, base, "ada", false), as(t, base, "bob", false)
	adaLines, bobLines := ada.Stream(t, base+"/events"), bob.Stream(t, base+"/events")
	time.Sleep(100 * time.Millisecond) // the streams are subscribed

	staff := as(t, base, "sam", true)
	if r := staff.Send(t, "POST", base+"/orders/7/ready", "application/json", `{"customer":"ada"}`); r.Status != 204 {
		t.Fatalf("ready = %d %s", r.Status, r.Body)
	}
	if got, ok := collect(adaLines, `<li class="notice">Your order 7 is ready</li>`, 3*time.Second); !ok || !strings.Contains(got, "event: orders-changed") {
		t.Errorf("ada's stream:\n%s", got)
	}
	if got, ok := collect(bobLines, "event: orders-changed", 3*time.Second); !ok {
		t.Errorf("bob's stream:\n%s", got)
	}
	if got, _ := collect(bobLines, "notice", 300*time.Millisecond); strings.Contains(got, "notice") {
		t.Errorf("bob got ada's notice:\n%s", got)
	}
}

// The stream has the route's access rule; publishing needs the staff role.
func TestRules(t *testing.T) {
	base := start(t)
	if r := sitetest.Send(t, "GET", base+"/events", "", "", "Accept", "text/event-stream"); r.Status != 401 {
		t.Errorf("anonymous stream = %d", r.Status)
	}
	if r := as(t, base, "ada", false).Send(t, "POST", base+"/orders/7/ready", "application/json", `{"customer":"ada"}`); r.Status != 403 {
		t.Errorf("customer publishing = %d", r.Status)
	}
}

// The page links the SSE extension and connects to /events; its list
// reloads on the signal and on every (re)connection.
func TestPage(t *testing.T) {
	base := start(t)
	ada := as(t, base, "ada", false)
	code, body := ada.Get(t, base+"/orders")
	if !strings.Contains(body, `hx-get="/orders/list"`) || !strings.Contains(body, "htmx:sse:after:connection from:body") {
		t.Errorf("list trigger:\n%s", body)
	}
	if lc, list := ada.Get(t, base+"/orders/list"); lc != 200 || !strings.Contains(list, `<ul id="order-list">`) {
		t.Errorf("list = %d %s", lc, list)
	}
	if code != 200 || !strings.Contains(body, `hx-sse:connect="/events"`) || !strings.Contains(body, "/_assets/hx-sse-") {
		t.Errorf("page:\n%s", body)
	}
}
