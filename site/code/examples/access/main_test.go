package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
)

const js = "application/json"

func start(t *testing.T) string {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL
}

// as returns a browser logged in as id with roles ("" for nobody).
func as(t *testing.T, base, id, roles string) *sitetest.Browser {
	b := sitetest.NewBrowser(t)
	if id != "" {
		if r := b.Send(t, "POST", base+"/demo-login", js, `{"id":"`+id+`","roles":"`+roles+`"}`); r.Status != 204 {
			t.Fatalf("demo login = %d %s", r.Status, r.Body)
		}
	}
	return b
}

func TestRules(t *testing.T) {
	base := start(t)
	cases := []struct {
		who, roles, path string
		want             int
	}{
		{"", "", "/", 200},
		{"", "", "/account", 401},
		{"7", "", "/account", 200},
		{"", "", "/users/7/orders", 401},
		{"7", "", "/users/7/orders", 200},
		{"7", "", "/users/8/orders", 403},
		{"1", "admin", "/users/8/orders", 200},
		{"", "", "/admin/stats", 401},
		{"7", "", "/admin/stats", 403},
		{"1", "admin", "/admin/stats", 200},
	}
	for _, c := range cases {
		r := as(t, base, c.who, c.roles).Send(t, "GET", base+c.path, "", "")
		if r.Status != c.want {
			t.Errorf("user %q roles %q GET %s = %d, want %d (%s)", c.who, c.roles, c.path, r.Status, c.want, r.Body)
		}
	}
	r := as(t, base, "7", "").Send(t, "GET", base+"/users/8/orders", "", "")
	if !strings.Contains(r.Body, "these are not your orders") {
		t.Errorf("403 body = %s", r.Body)
	}
}

// The first wrong codes are free; from the fourth, each one makes the
// client wait: the next request is a 429 with Retry-After, even with a
// good code.
func TestCouponLimit(t *testing.T) {
	base := start(t)
	var got []int
	for range 4 {
		got = append(got, sitetest.Send(t, "POST", base+"/api/coupons/check", js, `{"code":"GUESS"}`).Status)
	}
	r := sitetest.Send(t, "POST", base+"/api/coupons/check", js, `{"code":"WELCOME10"}`)
	if fmt.Sprint(got) != "[404 404 404 404]" || r.Status != 429 || r.Header.Get("Retry-After") != "1" {
		t.Errorf("statuses %v; good code then %d, Retry-After %q", got, r.Status, r.Header.Get("Retry-After"))
	}
}
