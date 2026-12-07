package devrun

import (
	"bytes"
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/devmail"
	"github.com/smxgit/tenon/internal/devui"
)

func devHandlerUI(t *testing.T) (*runner, http.Handler) {
	t.Helper()
	r := &runner{}
	r.ui = devui.New(devui.Options{Addr: "localhost:8080"})
	return r, r.devHandler()
}

func inbox(r *runner) string {
	req := httptest.NewRequest("GET", "http://localhost:8080/_tenon/mail", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	w := httptest.NewRecorder()
	r.ui.ServeHTTP(w, req)
	return w.Body.String()
}

func TestDevSocket(t *testing.T) {
	r, h := devHandlerUI(t)
	body, _ := json.Marshal(capturedMail{From: "a@x.test", To: []string{"b@y.test"}, Raw: []byte("Subject: Hello there\r\n\r\nx")})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "http://tenon-dev/mail", bytes.NewReader(body)))
	if w.Code != http.StatusNoContent {
		t.Fatalf("POST /mail = %d %s", w.Code, w.Body)
	}
	if !strings.Contains(inbox(r), "Hello there") {
		t.Error("message not in the inbox")
	}
	big, _ := json.Marshal(capturedMail{From: "a@x.test", To: []string{"b@y.test"}, Raw: make([]byte, devmail.MaxMessage+1)})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "http://tenon-dev/mail", bytes.NewReader(big)))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("big = %d", w.Code)
	}
	for _, c := range []struct {
		method, path, body string
		code               int
	}{
		{"GET", "/mail", "", http.StatusMethodNotAllowed},
		{"POST", "/other", "{}", http.StatusNotFound},
		{"POST", "/mail", "not json", http.StatusBadRequest},
	} {
		w = httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, "http://tenon-dev"+c.path, strings.NewReader(c.body)))
		if w.Code != c.code {
			t.Errorf("%s %s = %d, want %d", c.method, c.path, w.Code, c.code)
		}
	}
}
