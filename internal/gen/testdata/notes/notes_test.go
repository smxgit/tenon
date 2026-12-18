package notes

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/smxgit/tenon/web"
)

// tmpdir is where the tests' temporary files go; TestGolden checks that
// nothing stays there.
var tmpdir = flag.String("tmpdir", "", "TMPDIR for the tests")

func TestMain(m *testing.M) {
	flag.Parse()
	if *tmpdir != "" {
		os.Setenv("TMPDIR", *tmpdir)
	}
	os.Exit(m.Run())
}

func bindErr(t *testing.T, err error) map[string]string {
	t.Helper()
	if err == nil {
		return nil
	}
	e, ok := err.(*web.Error)
	if !ok {
		t.Fatalf("error %T %v", err, err)
	}
	return e.Fields
}

func TestNoteInput(t *testing.T) {
	r := httptest.NewRequest("POST", "/notes/7?tag=a&tag=b&ref=0190a2b4-7c3d-7e00-8000-000000000001&wait=2s&client=10.0.0.1&ratio=0.5&size=9",
		strings.NewReader("title=++Hello++&done=on"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("X-Token", "tok")
	r.AddCookie(&http.Cookie{Name: "theme", Value: "dark"})
	r.SetPathValue("id", "7")
	var in NoteInput
	if err := in.Bind(r); err != nil {
		t.Fatal(err)
	}
	if in.ID != 7 || in.Page != 1 || len(in.Tags) != 2 || in.Title != "Hello" || !in.Done || in.Status != "open" ||
		in.Token != "tok" || in.Theme != "dark" || in.Wait.Seconds() != 2 || in.Client.String() != "10.0.0.1" ||
		in.Ratio != 0.5 || in.Size != 9 {
		t.Fatalf("%+v", in)
	}
}

func TestNoteInputErrors(t *testing.T) {
	r := httptest.NewRequest("POST", "/notes/x?page=0&tag=a&tag=b&tag=c&tag=d&size=300", strings.NewReader("title=+&status=gone"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("id", "x")
	var in NoteInput
	// A malformed path parameter means no such resource.
	if e, ok := in.Bind(r).(*web.Error); !ok || e.Status != 404 {
		t.Fatalf("bad path parameter: %v", e)
	}
	r = httptest.NewRequest("GET", "/notes/1?size=300&page=0", nil)
	r.SetPathValue("id", "1")
	// Conversion errors stop before validation.
	if got := bindErr(t, in.Bind(r)); got["size"] != "is out of range" || len(got) != 1 {
		t.Fatalf("%v", got)
	}
	r = httptest.NewRequest("POST", "/notes/1?page=0&tag=a&tag=b&tag=c&tag=d&ratio=2", strings.NewReader("title=+&status=gone"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("id", "1")
	got := bindErr(t, in.Bind(r))
	want := map[string]string{"page": "at least 1", "tag": "at most 3 items", "title": "is required", "status": "is not an allowed value", "ratio": "at most 1.5"}
	if len(got) != len(want) {
		t.Fatalf("%v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q want %q", k, got[k], v)
		}
	}
}

func TestCreateInput(t *testing.T) {
	r := httptest.NewRequest("POST", "/orgs/acme", strings.NewReader(`{"email":"ada@example.com","name":"Ada","when":"2026-01-02T03:04:05Z"}`))
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("org", "acme")
	var in CreateInput
	if err := in.Bind(r); err != nil || in.Org != "acme" || in.Email != "ada@example.com" || in.When.Year() != 2026 {
		t.Fatalf("%v %+v", err, in)
	}
	// A body cannot set fields that are not json-tagged.
	r = httptest.NewRequest("POST", "/orgs/acme", strings.NewReader(`{"email":"a@b.c","Org":"evil"}`))
	r.Header.Set("Content-Type", "application/json")
	r.SetPathValue("org", "acme")
	if err := in.Bind(r); err == nil {
		t.Fatal("unknown member accepted")
	}
	r = httptest.NewRequest("POST", "/orgs/acme", strings.NewReader(`{"email":"nope","name":"Ada Lovelace!"}`))
	r.Header.Set("Content-Type", "application/json")
	got := bindErr(t, (&CreateInput{}).Bind(r))
	if got["email"] != "must be an email address" || got["name"] != "at most 10 characters" {
		t.Fatalf("%v", got)
	}
	// No body: required fields are reported.
	r = httptest.NewRequest("POST", "/orgs/acme", nil)
	if got := bindErr(t, (&CreateInput{}).Bind(r)); got["email"] != "is required" {
		t.Fatalf("%v", got)
	}
}

func TestOthers(t *testing.T) {
	r := httptest.NewRequest("GET", "/?n=x", nil)
	if err := (&Empty{}).Bind(r); err != nil {
		t.Fatal(err)
	}
	if got := bindErr(t, (&Checked{}).Bind(r)); got["n"] != "must be an integer" {
		t.Fatalf("%v", got)
	}
}

func FuzzNoteInput(f *testing.F) {
	f.Add("7", "page=2&tag=a&wait=1s", "title=x&done=on")
	f.Add("", "ratio=NaN&size=-1&ref=zz", "status=closed")
	f.Fuzz(func(t *testing.T, id, query, form string) {
		r, err := http.NewRequest("POST", "/n?"+query, strings.NewReader(form))
		if err != nil {
			return
		}
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetPathValue("id", id)
		var in NoteInput
		if err := in.Bind(r); err != nil {
			if _, ok := err.(*web.Error); !ok {
				t.Fatalf("non-web error %T: %v", err, err)
			}
			return
		}
		if in.Page < 1 || in.Page > 100 || len(in.Tags) > 3 || in.Title == "" || in.Ratio > 1.5 {
			t.Fatalf("validated input out of bounds: %+v", in)
		}
	})
}

func TestControllers(t *testing.T) {
	r := web.NewRouter(web.RouterOptions{})
	r.Access(web.Require(deny{}))
	r.Mount(&NoteAPI{prefix: "n:"})
	r.Mount(&Pages{}, web.Public())
	for _, c := range []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"GET", "/api/notes/1?title=x", "", 403, ""},
		{"POST", "/api/notes", `{"email":"a@b.co"}`, 200, `{"message":"a@b.co"}`},
		{"PUT", "/api/notes/acme", `{"email":"a@b.co"}`, 403, ""},
		{"GET", "/about", "", 200, `{"message":"about"}`},
	} {
		req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		if c.body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != c.code || c.want != "" && strings.TrimSpace(rec.Body.String()) != c.want {
			t.Errorf("%s %s = %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
}

type deny struct{}

func (deny) Authorize(*http.Request) error { return web.Forbidden("no") }
func (deny) String() string                { return "deny" }

// An oversized form is a body-size error, which the router answers with a
// 413, not a form bound with empty fields.
func TestFormTooBig(t *testing.T) {
	r := httptest.NewRequest("POST", "/notes/7", strings.NewReader("title="+strings.Repeat("x", 2<<20)))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Body = http.MaxBytesReader(httptest.NewRecorder(), r.Body, 1<<20)
	r.SetPathValue("id", "7")
	var in NoteInput
	if _, ok := errors.AsType[*http.MaxBytesError](in.Bind(r)); !ok {
		t.Fatal("no MaxBytesError")
	}
}

var (
	png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	pdf = []byte("%PDF-1.7\n")
)

func attach(t *testing.T, file []byte, scans ...[]byte) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fw, _ := w.CreateFormFile("file", "photo.png")
	fw.Write(file)
	for _, s := range scans {
		sw, _ := w.CreateFormFile("scans", "scan.pdf")
		sw.Write(s)
	}
	w.WriteField("note", "hi")
	w.Close()
	r := httptest.NewRequest("POST", "/attach", &buf)
	r.Header.Set("Content-Type", w.FormDataContentType())
	t.Cleanup(func() {
		if r.MultipartForm != nil {
			r.MultipartForm.RemoveAll() // what the router does after the handler
		}
	})
	return r
}

func TestAttach(t *testing.T) {
	var in AttachInput
	if err := in.Bind(attach(t, png, pdf, pdf)); err != nil {
		t.Fatal(err)
	}
	if in.File.Type != "image/png" || in.File.Name != "photo.png" || len(in.Scans) != 2 || in.Scans[1].Type != "application/pdf" || in.Note != "hi" {
		t.Fatalf("%+v", in)
	}
	if got := (&AttachInput{}).FileBytes(); got != 8<<20 {
		t.Errorf("FileBytes = %d, want %d", got, 8<<20)
	}
	big := append(bytes.Clone(png), make([]byte, 6<<20)...)
	in = AttachInput{}
	if f := bindErr(t, in.Bind(attach(t, big))); f["file"] != "must be at most 5 MB" {
		t.Errorf("errors = %v", f)
	}
	in = AttachInput{}
	if f := bindErr(t, in.Bind(attach(t, pdf, png))); f["scans"] != "must be one of: application/pdf" {
		t.Errorf("errors = %v", f)
	}
	r := httptest.NewRequest("POST", "/attach", strings.NewReader("note=x"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	in = AttachInput{}
	if e, ok := in.Bind(r).(*web.Error); !ok || e.Status != 400 {
		t.Errorf("urlencoded body: %v", e)
	}
}
