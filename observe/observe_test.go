package observe

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

const validTraceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"

func TestNewLogger(t *testing.T) {
	var buf bytes.Buffer
	log, err := NewLogger(&buf, LogConfig{Level: slog.LevelWarn, Format: "json"})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hidden")
	log.Warn("shown", "k", "v")
	var rec map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &rec); err != nil {
		t.Fatalf("not one JSON record: %q: %v", buf.String(), err)
	}
	if rec["msg"] != "shown" || rec["k"] != "v" {
		t.Fatalf("record = %v", rec)
	}

	buf.Reset()
	log, err = NewLogger(&buf, LogConfig{Format: "text"})
	if err != nil {
		t.Fatal(err)
	}
	log.Info("hello")
	if !strings.Contains(buf.String(), "msg=hello") {
		t.Fatalf("text output = %q", buf.String())
	}

	if _, err := NewLogger(&buf, LogConfig{Format: "xml"}); err == nil {
		t.Fatal("format xml accepted")
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	var buf bytes.Buffer
	log, _ := NewLogger(&buf, LogConfig{})
	var gotID string
	h := RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotID = RequestIDFrom(r.Context())
		log.With("component", "test").WithGroup("g").InfoContext(r.Context(), "handled")
	}))

	tests := []struct {
		name, incoming string
		keep           bool
	}{
		{"none", "", false},
		{"valid", "abc-123_x.y:z", true},
		{"injection", "x\ny", false},
		{"spaces", "a b", false},
		{"too long", strings.Repeat("a", 129), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			buf.Reset()
			req := httptest.NewRequest("GET", "/", nil)
			if tt.incoming != "" {
				req.Header.Set(RequestIDHeader, tt.incoming)
			}
			req.Header.Set("Traceparent", validTraceparent)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if tt.keep && gotID != tt.incoming {
				t.Fatalf("id = %q, want %q", gotID, tt.incoming)
			}
			if !tt.keep && (gotID == tt.incoming || len(gotID) != 36) {
				t.Fatalf("id = %q, want a generated UUID", gotID)
			}
			if rec.Header().Get(RequestIDHeader) != gotID {
				t.Fatalf("response header = %q, want %q", rec.Header().Get(RequestIDHeader), gotID)
			}
			out := buf.String()
			for _, want := range []string{`"request_id":"` + gotID + `"`, `"trace_id":"4bf92f3577b34da6a3ce929d0e0e4736"`, `"span_id":"00f067aa0ba902b7"`} {
				if !strings.Contains(out, want) {
					t.Fatalf("log %q does not contain %s", out, want)
				}
			}
		})
	}
}

func TestLogWithoutRequestContext(t *testing.T) {
	var buf bytes.Buffer
	log, _ := NewLogger(&buf, LogConfig{})
	log.InfoContext(context.Background(), "x")
	if strings.Contains(buf.String(), "request_id") {
		t.Fatalf("request_id logged without a request: %s", buf.String())
	}
}

func TestParseTraceparent(t *testing.T) {
	tc, ok := ParseTraceparent(validTraceparent)
	if !ok || tc.TraceID != "4bf92f3577b34da6a3ce929d0e0e4736" || tc.SpanID != "00f067aa0ba902b7" || !tc.Sampled {
		t.Fatalf("ParseTraceparent = %+v, %v", tc, ok)
	}
	for _, bad := range []string{
		"",
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-0",
		"00-4BF92F3577B34DA6A3CE929D0E0E4736-00f067aa0ba902b7-01",
		"00-00000000000000000000000000000000-00f067aa0ba902b7-01",
		"00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01",
		"ff-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
		"00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01-extra",
		"01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01extra",
		"00_4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01",
	} {
		if _, ok := ParseTraceparent(bad); ok {
			t.Errorf("ParseTraceparent(%q) accepted", bad)
		}
	}
	if tc, ok := ParseTraceparent("01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00-future"); !ok || tc.Sampled {
		t.Errorf("future version: %+v, %v", tc, ok)
	}
}

func FuzzParseTraceparent(f *testing.F) {
	f.Add(validTraceparent)
	f.Add("01-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-00-x")
	f.Fuzz(func(t *testing.T, h string) {
		tc, ok := ParseTraceparent(h)
		if ok && (len(tc.TraceID) != 32 || len(tc.SpanID) != 16) {
			t.Fatalf("bad trace context %+v from %q", tc, h)
		}
	})
}

type checkFunc func(context.Context) error

func (f checkFunc) CheckHealth(ctx context.Context) error { return f(ctx) }

func get(t *testing.T, h http.Handler, method string) (int, Report, http.Header) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, "/", nil))
	var r Report
	if method == "GET" && rec.Code != http.StatusMethodNotAllowed {
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatalf("body %q: %v", rec.Body.String(), err)
		}
	}
	return rec.Code, r, rec.Header()
}

func TestHealth(t *testing.T) {
	var logs bytes.Buffer
	h := NewHealth(slog.New(slog.NewTextHandler(&logs, nil)), time.Second)
	var dbErr error
	h.Add("db", checkFunc(func(context.Context) error { return dbErr }))
	h.Add("cache", checkFunc(func(context.Context) error { return nil }))

	if code, _, _ := get(t, h.LivezHandler(), "GET"); code != 200 {
		t.Fatalf("livez = %d", code)
	}
	if code, r, _ := get(t, h.ReadyzHandler(), "GET"); code != 503 || r.Status != StatusDown {
		t.Fatalf("readyz before ready = %d %+v", code, r)
	}

	h.SetReady(true)
	code, r, hdr := get(t, h.ReadyzHandler(), "GET")
	if code != 200 || r.Status != StatusUp || len(r.Checks) != 2 {
		t.Fatalf("readyz = %d %+v", code, r)
	}
	if hdr.Get("Content-Type") != "application/json" || hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers = %v", hdr)
	}

	dbErr = errors.New("connection refused to 10.0.0.5")
	code, r, _ = get(t, h.ReadyzHandler(), "GET")
	if code != 503 || r.Checks[0] != (CheckResult{"db", StatusDown}) || r.Checks[1].Status != StatusUp {
		t.Fatalf("readyz with failing db = %d %+v", code, r)
	}
	if !strings.Contains(logs.String(), "connection refused") {
		t.Fatalf("failure not logged: %s", logs.String())
	}

	h.SetReady(false)
	if code, _, _ := get(t, h.ReadyzHandler(), "GET"); code != 503 {
		t.Fatalf("readyz while draining = %d", code)
	}

	if code, _, hdr := get(t, h.ReadyzHandler(), "POST"); code != 405 || hdr.Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST = %d %v", code, hdr)
	}
	rec := httptest.NewRecorder()
	h.LivezHandler().ServeHTTP(rec, httptest.NewRequest("HEAD", "/", nil))
	if rec.Code != 200 || rec.Body.Len() != 0 {
		t.Fatalf("HEAD = %d, body %q", rec.Code, rec.Body.String())
	}
}

func TestHealthTimeoutAndPanic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := NewHealth(slog.New(slog.DiscardHandler), 2*time.Second)
		block := make(chan struct{})
		h.Add("stuck", checkFunc(func(context.Context) error { <-block; return nil }))
		h.Add("panics", checkFunc(func(context.Context) error { panic("boom") }))
		h.Add("ok", checkFunc(func(context.Context) error { return nil }))

		begin := time.Now()
		r := h.Check(t.Context())
		if elapsed := time.Since(begin); elapsed != 2*time.Second {
			t.Errorf("Check took %v, want the 2s timeout", elapsed)
		}
		want := []CheckResult{{"stuck", StatusDown}, {"panics", StatusDown}, {"ok", StatusUp}}
		if r.Status != StatusDown || len(r.Checks) != 3 {
			t.Fatalf("report = %+v", r)
		}
		for i := range want {
			if r.Checks[i] != want[i] {
				t.Fatalf("check %d = %+v, want %+v", i, r.Checks[i], want[i])
			}
		}
		close(block)
	})
}

func TestWithTrace(t *testing.T) {
	tr := Trace{TraceID: "4bf92f3577b34da6a3ce929d0e0e4736", SpanID: "00f067aa0ba902b7", Sampled: true}
	got, ok := TraceFrom(WithTrace(context.Background(), tr))
	if !ok || got != tr {
		t.Errorf("TraceFrom = %+v, %v", got, ok)
	}
}
