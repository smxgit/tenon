package files

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// deadlineRecorder records the write deadline a handler sets.
type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error { d.deadline = t; return nil }

// TestDownloadDeadline checks that sending a file extends the write
// deadline to files.download-timeout, so that server.write-timeout does not
// cut large files.
func TestDownloadDeadline(t *testing.T) {
	s, _ := newTestStore(t, Config{DownloadTimeout: time.Hour})
	f, _ := s.Write(t.Context(), Public, "a.txt", "text/plain", strings.NewReader("hello"))
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	req := httptest.NewRequest("GET", "/files/"+f.Key, nil)
	req.SetPathValue("key", f.Key)
	s.servePublic(w, req)
	if d := time.Until(w.deadline); w.Code != 200 || d < 59*time.Minute || d > time.Hour {
		t.Errorf("public: %d, deadline in %v", w.Code, d)
	}
	v, err := s.Download(context.Background(), Public, f.Key)
	if err != nil {
		t.Fatal(err)
	}
	w = &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	v.(http.Handler).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if d := time.Until(w.deadline); d < 59*time.Minute {
		t.Errorf("download: deadline in %v", d)
	}
}
