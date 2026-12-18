package sse

import (
	"regexp"
	"strings"
	"testing"
)

func TestTopic(t *testing.T) {
	if got := Topic("user", "42"); got != "user:42" {
		t.Errorf("Topic(user, 42) = %q", got)
	}
	email := Topic("user", "Zoé@Example.com")
	if !validTopic(email) || email != Topic("user", "Zoé@Example.com") || email == Topic("user", "zoé@example.com") {
		t.Errorf("Topic of an e-mail = %q", email)
	}
	if a, b, c := Topic("a_b"), Topic("a", "b"), Topic("a:b"); a == b || a == c || b == c {
		t.Errorf("collisions: %q %q %q", a, b, c)
	}
	long := strings.Repeat("x", 500)
	l1, l2 := Topic("user", long+"1"), Topic("user", long+"2")
	if !validTopic(l1) || len(l1) > 128 || !regexp.MustCompile(`__[0-9a-f]{32}$`).MatchString(l1) || l1 == l2 {
		t.Errorf("long topics %q, %q", l1, l2)
	}
}

func FuzzTopic(f *testing.F) {
	f.Add("user", "Zoé@Example.com")
	f.Add("", "")
	f.Fuzz(func(t *testing.T, a, b string) {
		got := Topic(a, b)
		if !validTopic(got) || got != Topic(a, b) {
			t.Fatalf("Topic(%q, %q) = %q", a, b, got)
		}
	})
}

func TestValidTopic(t *testing.T) {
	for _, s := range []string{"orders", "user:42", "a.b-c_d"} {
		if !validTopic(s) {
			t.Errorf("validTopic(%q) = false", s)
		}
	}
	for _, s := range []string{"", "Orders", "a b", "a/b", strings.Repeat("a", 129), "é"} {
		if validTopic(s) {
			t.Errorf("validTopic(%q) = true", s)
		}
	}
}
