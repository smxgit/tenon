package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// fileIn stands for a generated input with file fields: it reads the
// whole body and declares 4 MiB of files.
type fileIn struct{ N int64 }

func (in *fileIn) Bind(r *http.Request) error {
	n, err := io.Copy(io.Discard, r.Body)
	in.N = n
	return err
}

func (*fileIn) FileBytes() int64 { return 4 << 20 }

type plainIn struct{ N int64 }

func (in *plainIn) Bind(r *http.Request) error {
	n, err := io.Copy(io.Discard, r.Body)
	in.N = n
	return err
}

type sizeOut struct {
	N int64 `json:"n"`
}

func limitRouter(opts RouterOptions) *Router {
	opts.Logger = slog.New(slog.DiscardHandler)
	r := NewRouter(opts)
	r.POST("/files", func(_ context.Context, in fileIn) (sizeOut, error) { return sizeOut{in.N}, nil }, Public())
	r.POST("/plain", func(_ context.Context, in plainIn) (sizeOut, error) { return sizeOut{in.N}, nil }, Public())
	r.Handle("POST", "/raw", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
		}
	}), Public())
	r.Handle("POST", "/tiny", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, err := io.Copy(io.Discard, req.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
		}
	}), Public(), MaxBody(10))
	return r
}

func post(h http.Handler, path string, n int) int {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", path, bytes.NewReader(make([]byte, n))))
	return w.Code
}

func TestLimitDefault(t *testing.T) {
	r := limitRouter(RouterOptions{})
	if code := post(r, "/plain", 2<<20); code != 413 {
		t.Errorf("2 MiB to a plain route = %d, want 413", code)
	}
	if code := post(r, "/raw", 2<<20); code != 413 {
		t.Errorf("2 MiB to a Handle route = %d, want 413", code)
	}
}

func TestLimitFileBytes(t *testing.T) {
	r := limitRouter(RouterOptions{})
	if code := post(r, "/files", 3<<20); code != 200 {
		t.Errorf("3 MiB to the file route = %d, want 200", code)
	}
	if code := post(r, "/files", 6<<20); code != 413 {
		t.Errorf("6 MiB to the file route = %d, want 413", code)
	}
	if code := post(r, "/plain", 2<<20); code != 413 {
		t.Errorf("the plain route = %d after the file route, want 413", code)
	}
}

func TestMaxBodyOption(t *testing.T) {
	r := limitRouter(RouterOptions{})
	if code := post(r, "/tiny", 10); code != 200 {
		t.Errorf("10 bytes = %d", code)
	}
	if code := post(r, "/tiny", 11); code != 413 {
		t.Errorf("11 bytes = %d, want 413", code)
	}
}

func TestLimitFallback(t *testing.T) {
	r := limitRouter(RouterOptions{})
	if code := post(r, "/nowhere", 2<<20); code != 404 && code != 405 {
		t.Errorf("unknown path = %d", code)
	}
}

func TestFileInputOnGetPanics(t *testing.T) {
	for _, m := range []string{"GET", "HEAD", "DELETE"} {
		func() {
			defer func() {
				v := recover()
				if v == nil || !strings.Contains(v.(string), "has file fields; use POST, PUT or PATCH") {
					t.Errorf("%s: panic = %v", m, v)
				}
			}()
			r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
			Register[fileIn](r.Root(), m, "/x", func(_ context.Context, in fileIn) (sizeOut, error) { return sizeOut{}, nil }, Public())
		}()
	}
}

// slowBody sends n bytes in ten pieces over d.
func slowBody(n int, d time.Duration) io.Reader {
	pr, pw := io.Pipe()
	go func() {
		for range 10 {
			time.Sleep(d / 10)
			if _, err := pw.Write(make([]byte, n/10)); err != nil {
				return
			}
		}
		pw.Close()
	}()
	return pr
}

func TestUploadDeadline(t *testing.T) {
	r := limitRouter(RouterOptions{UploadTimeout: 3 * time.Second})
	ts := httptest.NewUnstartedServer(r)
	ts.Config.ReadTimeout = 150 * time.Millisecond
	ts.Config.WriteTimeout = 150 * time.Millisecond
	ts.Start()
	defer ts.Close()
	res, err := http.Post(ts.URL+"/files", "application/octet-stream", slowBody(10000, 600*time.Millisecond))
	if err != nil {
		t.Fatalf("slow upload: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Errorf("slow upload = %d, want 200", res.StatusCode)
	}
	res, err = http.Post(ts.URL+"/plain", "application/octet-stream", slowBody(10000, 600*time.Millisecond))
	if err == nil {
		res.Body.Close()
		if res.StatusCode == 200 {
			t.Error("a slow body to a plain route got 200 past the read timeout")
		}
	}
}

// A Handle route with MaxBody that parses a large multipart form itself
// leaves no temporary file: the limit hands it a copy of the request,
// which net/http does not clean.
func TestMaxBodyHandleRemovesForm(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.Handle("POST", "/big", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if _, _, err := req.FormFile("f"); err != nil {
			http.Error(w, err.Error(), 400)
		}
	}), Public(), MaxBody(64<<20))
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("f", "big.bin")
	fw.Write(make([]byte, 33<<20)) // over FormFile's 32 MB in memory
	mw.Close()
	req := httptest.NewRequest("POST", "/big", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}
