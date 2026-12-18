package sse

import (
	"strings"
	"testing"
	"time"
)

func TestConfigCheck(t *testing.T) {
	if err := testConfig().check(); err != nil {
		t.Fatal(err)
	}
	for key, c := range map[string]Config{
		"sse.keep-alive":  {KeepAlive: -time.Second, Retry: time.Second, MaxStreams: 1, MaxAge: time.Minute},
		"sse.retry":       {KeepAlive: time.Second, MaxStreams: 1, MaxAge: time.Minute},
		"sse.max-streams": {KeepAlive: time.Second, Retry: time.Second, MaxAge: time.Minute},
		"sse.max-age":     {KeepAlive: time.Second, Retry: time.Second, MaxStreams: 1},
	} {
		if err := c.check(); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: %v", key, err)
		}
	}
}

func TestSubscribeChecks(t *testing.T) {
	h := newHub(testConfig(), nil)
	if _, err := h.Subscribe(t.Context()); err == nil {
		t.Error("no topic accepted")
	}
	if _, err := h.Subscribe(t.Context(), "orders", "Bad"); err == nil {
		t.Error("an invalid topic accepted")
	}
}
