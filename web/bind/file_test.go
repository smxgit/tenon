package bind

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strings"
	"testing"

	"github.com/smxgit/tenon/web"
)

var pngData = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR rest of the image")

type part struct {
	field, filename, ctype string
	data                   []byte
}

func multipartBody(t *testing.T, parts ...part) (string, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="`+p.field+`"; filename="`+p.filename+`"`)
		if p.ctype != "" {
			h.Set("Content-Type", p.ctype)
		}
		pw, err := w.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		pw.Write(p.data)
	}
	w.Close()
	return w.FormDataContentType(), &buf
}

func multipartRequest(t *testing.T, parts ...part) *http.Request {
	t.Helper()
	ct, body := multipartBody(t, parts...)
	r := httptest.NewRequest("POST", "/up", body)
	r.Header.Set("Content-Type", ct)
	if err := ParseBody(r, true); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.MultipartForm.RemoveAll() })
	return r
}

func TestFileReads(t *testing.T) {
	r := multipartRequest(t, part{"avatar", `C:\fakepath\me.png`, "image/png", pngData})
	var e Errors
	var u web.Upload
	File(&e, "avatar", &u, r, "avatar", 1<<20, []string{"image/png"})
	if err := e.Err(); err != nil {
		t.Fatal(err)
	}
	if u.Name != "me.png" || u.Size != int64(len(pngData)) || u.Type != "image/png" {
		t.Fatalf("upload = %+v", u)
	}
	f, err := u.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got, _ := io.ReadAll(f); !bytes.Equal(got, pngData) {
		t.Errorf("content = %q", got)
	}
}

func TestFileNoneChosen(t *testing.T) {
	r := multipartRequest(t, part{"avatar", "", "application/octet-stream", nil})
	var e Errors
	var u web.Upload
	File(&e, "avatar", &u, r, "avatar", 10, []string{"image/png"})
	if !u.IsZero() || e.Err() != nil {
		t.Fatalf("upload = %+v, err %v", u, e.Err())
	}
	RequiredFile(&e, "avatar", u)
	if got := fields(t, &e)["avatar"]; got != "is required" {
		t.Errorf("required = %q", got)
	}
}

func TestFileProblems(t *testing.T) {
	for _, c := range []struct {
		name  string
		parts []part
		max   int64
		types []string
		want  string
	}{
		{"too big", []part{{"f", "a.png", "", pngData[:11]}}, 10, []string{"image/png"}, "must be at most 10 B"},
		{"wrong type", []part{{"f", "a.txt", "", []byte("hello")}}, 100, []string{"image/png"}, "must be one of: image/png"},
		{"refused", []part{{"f", "a.txt", "text/plain", []byte("<html><script>x</script>")}}, 100, []string{"text/plain", "text/html"}, "this type of file is not accepted"},
		{"two", []part{{"f", "a.png", "", pngData}, {"f", "b.png", "", pngData}}, 100, []string{"image/png"}, "expected one file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := multipartRequest(t, c.parts...)
			var e Errors
			var u web.Upload
			File(&e, "f", &u, r, "f", c.max, c.types)
			if got := fields(t, &e)["f"]; got != c.want {
				t.Errorf("error = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFilesMax(t *testing.T) {
	p := part{"scans", "a.png", "", pngData}
	r := multipartRequest(t, p, p, p)
	var e Errors
	var us []web.Upload
	Files(&e, "scans", &us, r, "scans", 1<<20, 2, []string{"image/png"})
	if got := fields(t, &e)["scans"]; got != "at most 2 files" {
		t.Errorf("error = %q", got)
	}
	r = multipartRequest(t, p, p)
	e = Errors{}
	Files(&e, "scans", &us, r, "scans", 1<<20, 2, []string{"image/png"})
	if e.Err() != nil || len(us) != 2 || us[1].Type != "image/png" {
		t.Errorf("files = %+v, err %v", us, e.Err())
	}
}

func TestSizeText(t *testing.T) {
	for n, want := range map[int64]string{10: "10 B", 5 << 20: "5 MB", 2 << 30: "2 GB", 1536: "1536 B", 3 << 10: "3 KB"} {
		if got := sizeText(n); got != want {
			t.Errorf("sizeText(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestParseBodyNotMultipart(t *testing.T) {
	r := httptest.NewRequest("POST", "/up", strings.NewReader("a=1"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	err := ParseBody(r, true)
	if e, ok := errors.AsType[*web.Error](err); !ok || e.Status != 400 {
		t.Fatalf("err = %v", err)
	}
	r = httptest.NewRequest("POST", "/up", strings.NewReader("a=1"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := ParseBody(r, false); err != nil || r.Form.Get("a") != "1" {
		t.Fatalf("err = %v, form %v", err, r.Form)
	}
}

func TestParseBodyTooBig(t *testing.T) {
	ct, body := multipartBody(t, part{"f", "a.png", "", bytes.Repeat([]byte("x"), 1024)})
	r := httptest.NewRequest("POST", "/up", body)
	r.Header.Set("Content-Type", ct)
	r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 100)
	if _, ok := errors.AsType[*http.MaxBytesError](ParseBody(r, true)); !ok {
		t.Fatal("no MaxBytesError")
	}
	r = httptest.NewRequest("POST", "/up", strings.NewReader("a="+strings.Repeat("x", 1000)))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 100)
	if _, ok := errors.AsType[*http.MaxBytesError](ParseBody(r, false)); !ok {
		t.Fatal("no MaxBytesError for a form")
	}
}

type spillIn struct{}

func (in *spillIn) Bind(r *http.Request) error { return ParseBody(r, true) }

func (*spillIn) FileBytes() int64 { return 4 << 20 }

// A body over the route's limit in the middle of a multipart stream is a
// 413 and leaves no temporary file behind.
func TestNoTempFilesLeft(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	r := web.NewRouter(web.RouterOptions{})
	r.POST("/up", func(context.Context, spillIn) (web.View, error) { return web.Redirect("/"), nil }, web.Public())
	big := bytes.Repeat([]byte("x"), 6<<20)
	for _, c := range []struct {
		parts int
		want  int
		size  int
	}{{3, 413, 2 << 20}, {1, 413, 6 << 20}, {1, 303, 2 << 20}} {
		var ps []part
		for range c.parts {
			ps = append(ps, part{"f", "a.bin", "", big[:c.size]})
		}
		ct, body := multipartBody(t, ps...)
		req := httptest.NewRequest("POST", "/up", body)
		req.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != c.want {
			t.Errorf("%d parts of %d = %d, want %d", c.parts, c.size, w.Code, c.want)
		}
		if req.MultipartForm != nil {
			req.MultipartForm.RemoveAll() // what net/http's server does after the handler
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%d parts of %d: temporary files left: %v", c.parts, c.size, left)
		}
	}
}
