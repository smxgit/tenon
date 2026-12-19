package web

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/smxgit/tenon/observe"
)

type user struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type getUser struct{ ID int64 }

func (in *getUser) Bind(r *http.Request) (err error) {
	in.ID, err = PathInt(r, "id")
	return err
}

type createUser struct{ Name string }

func (in *createUser) Bind(r *http.Request) error {
	var body struct {
		Name string `json:"name"`
	}
	if err := DecodeJSON(r, &body); err != nil {
		return err
	}
	in.Name = body.Name
	return nil
}

type rawBind struct{}

func (*rawBind) Bind(*http.Request) error { return errors.New("strconv: secret internal detail") }

func newTestRouter(t *testing.T) (*Router, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	log, err := observe.NewLogger(&logs, observe.LogConfig{})
	if err != nil {
		t.Fatal(err)
	}
	r := NewRouter(RouterOptions{Logger: log, MaxBodyBytes: 64})
	r.Use(observe.RequestID)
	return r, &logs
}

func do(h http.Handler, method, target, body string, hdr ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q, body %q", ct, rec.Body.String())
	}
	var p problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("problem body %q: %v", rec.Body.String(), err)
	}
	return p
}

type roleRule string

func (r roleRule) Authorize(req *http.Request) error {
	if req.Header.Get("X-Role") != string(r) {
		return Forbidden("role " + string(r) + " required")
	}
	return nil
}

func (r roleRule) String() string { return "role=" + string(r) }

func TestAPITypedHandlers(t *testing.T) {
	r, logs := newTestRouter(t)
	api := r.Group("/api/users", Public())
	api.GET("/{id}", func(ctx context.Context, in getUser) (user, error) {
		if in.ID == 404 {
			return user{}, NotFound("no such user")
		}
		if in.ID == 500 {
			return user{}, fmt.Errorf("db: password=hunter2 refused")
		}
		if in.ID == 410 {
			return user{}, fmt.Errorf("find user: %w", sql.ErrNoRows)
		}
		if in.ID == 422 {
			return user{}, Invalid(map[string]string{"name": "required", "email": "invalid"})
		}
		SetHeader(ctx, "X-Extra", "yes")
		return user{ID: in.ID, Name: "ann"}, nil
	})
	api.POST("/", func(_ context.Context, in createUser) (Created[user], error) {
		return Created[user]{user{ID: 1, Name: in.Name}}, nil
	})
	api.DELETE("/{id}", func(context.Context, getUser) (NoContent, error) { return NoContent{}, nil })
	api.GET("/raw", func(context.Context, rawBind) (user, error) { return user{}, nil })

	t.Run("ok", func(t *testing.T) {
		rec := do(r, "GET", "/api/users/7", "")
		if rec.Code != 200 || rec.Body.String() != `{"id":7,"name":"ann"}`+"\n" ||
			rec.Header().Get("Content-Type") != "application/json" || rec.Header().Get("X-Extra") != "yes" {
			t.Fatalf("got %d %v %q", rec.Code, rec.Header(), rec.Body.String())
		}
	})
	t.Run("client error", func(t *testing.T) {
		rec := do(r, "GET", "/api/users/404", "", observe.RequestIDHeader, "req-1")
		p := decodeProblem(t, rec)
		if rec.Code != 404 || p.Status != 404 || p.Code != "not_found" || p.Detail != "no such user" ||
			p.Title != "Not Found" || p.RequestID != "req-1" {
			t.Fatalf("problem = %+v", p)
		}
	})
	t.Run("no rows", func(t *testing.T) {
		logs.Reset()
		rec := do(r, "GET", "/api/users/410", "")
		if p := decodeProblem(t, rec); rec.Code != 404 || p.Code != "not_found" || strings.Contains(logs.String(), "find user") {
			t.Fatalf("problem = %+v, logs %s", p, logs.String())
		}
	})
	t.Run("internal error hidden", func(t *testing.T) {
		logs.Reset()
		rec := do(r, "GET", "/api/users/500", "")
		p := decodeProblem(t, rec)
		if rec.Code != 500 || p.Detail != "internal error" || strings.Contains(rec.Body.String(), "hunter2") {
			t.Fatalf("problem = %s", rec.Body.String())
		}
		if !strings.Contains(logs.String(), "hunter2") || !strings.Contains(logs.String(), `"request_id":"`+p.RequestID) {
			t.Fatalf("failure not logged with request id: %s", logs.String())
		}
	})
	t.Run("validation fields sorted", func(t *testing.T) {
		p := decodeProblem(t, do(r, "GET", "/api/users/422", ""))
		if len(p.Errors) != 2 || p.Errors[0].Field != "email" || p.Errors[1] != (fieldError{"name", "required"}) {
			t.Fatalf("errors = %+v", p.Errors)
		}
	})
	t.Run("bad path param", func(t *testing.T) {
		p := decodeProblem(t, do(r, "GET", "/api/users/abc", ""))
		if p.Status != 400 || !strings.Contains(p.Detail, "path parameter id") {
			t.Fatalf("problem = %+v", p)
		}
	})
	t.Run("raw bind error is generic", func(t *testing.T) {
		rec := do(r, "GET", "/api/users/raw", "")
		p := decodeProblem(t, rec)
		if p.Status != 400 || strings.Contains(rec.Body.String(), "secret internal detail") {
			t.Fatalf("problem = %s", rec.Body.String())
		}
	})
	t.Run("created", func(t *testing.T) {
		rec := do(r, "POST", "/api/users", `{"name":"bob"}`, "Content-Type", "application/json")
		if rec.Code != 201 || rec.Body.String() != `{"id":1,"name":"bob"}`+"\n" {
			t.Fatalf("got %d %q", rec.Code, rec.Body.String())
		}
	})
	t.Run("unknown json field", func(t *testing.T) {
		p := decodeProblem(t, do(r, "POST", "/api/users", `{"name":"bob","admin":true}`, "Content-Type", "application/json"))
		if p.Status != 400 {
			t.Fatalf("problem = %+v", p)
		}
	})
	t.Run("wrong content type", func(t *testing.T) {
		p := decodeProblem(t, do(r, "POST", "/api/users", `{"name":"bob"}`, "Content-Type", "text/plain"))
		if p.Status != 415 {
			t.Fatalf("problem = %+v", p)
		}
	})
	t.Run("body too large", func(t *testing.T) {
		body := `{"name":"` + strings.Repeat("x", 100) + `"}`
		p := decodeProblem(t, do(r, "POST", "/api/users", body, "Content-Type", "application/json"))
		if p.Status != 413 || !strings.Contains(p.Detail, "64 bytes") {
			t.Fatalf("problem = %+v", p)
		}
	})
	t.Run("no content", func(t *testing.T) {
		rec := do(r, "DELETE", "/api/users/3", "")
		if rec.Code != 204 || rec.Body.Len() != 0 {
			t.Fatalf("got %d %q", rec.Code, rec.Body.String())
		}
	})
	t.Run("prefix route is exact", func(t *testing.T) {
		if rec := do(r, "POST", "/api/users/", `{}`, "Content-Type", "application/json"); rec.Code != 404 {
			t.Fatalf("trailing slash matched: %d", rec.Code)
		}
	})
}

func TestAccessRules(t *testing.T) {
	r, _ := newTestRouter(t)
	admin := r.Group("/admin", Require(roleRule("admin")))
	admin.GET("/stats", func(context.Context, NoInput) (string, error) { return "ok", nil })
	admin.GET("/health", func(context.Context, NoInput) (string, error) { return "up", nil }, Public())
	pages := r.Group("/", Public())
	pages.GET("/", func(context.Context, NoInput) (View, error) { return text("home"), nil })

	if rec := do(r, "GET", "/admin/stats", ""); rec.Code != 403 || decodeProblem(t, rec).Detail != "role admin required" {
		t.Fatalf("without role: %d %s", rec.Code, rec.Body.String())
	}
	if rec := do(r, "GET", "/admin/stats", "", "X-Role", "admin"); rec.Code != 200 {
		t.Fatalf("with role: %d", rec.Code)
	}
	if rec := do(r, "GET", "/admin/health", ""); rec.Code != 200 {
		t.Fatalf("public override: %d", rec.Code)
	}
	want := []string{
		"GET /admin/stats role=admin  string false",
		"GET /admin/health public  string false",
		"GET /{$} public  web.View true",
		"GET " + HTMXPath() + " public   false",
	}
	var got []string
	for _, rt := range r.Routes() {
		got = append(got, fmt.Sprint(rt.Method, " ", rt.Pattern, " ", rt.Access, " ", rt.Input, " ", rt.Output, " ", rt.HTML))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Routes =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestRegistrationPanics(t *testing.T) {
	tests := []struct {
		name string
		f    func(r *Router)
		want string
	}{
		{"no access rule", func(r *Router) {
			r.Group("/api").GET("/x", func(context.Context, NoInput) (int, error) { return 0, nil })
		}, "declares no access rule"},
		{"bad pattern", func(r *Router) {
			r.Group("/api", Public()).GET("x", func(context.Context, NoInput) (int, error) { return 0, nil })
		}, "must start with /"},
		{"after serving", func(r *Router) {
			do(r, "GET", "/", "")
			r.Group("/", Public()).GET("/late", func(context.Context, NoInput) (View, error) { return nil, nil })
		}, "after the router started serving"},
		{"dev UI path", func(r *Router) {
			r.Group("/_tenon", Public()).GET("/x", func(context.Context, NoInput) (int, error) { return 0, nil })
		}, "reserved for the Dev UI"},
		{"dev UI root", func(r *Router) {
			r.Group("/", Public()).GET("/_tenon", func(context.Context, NoInput) (int, error) { return 0, nil })
		}, "reserved for the Dev UI"},
		{"use after serving", func(r *Router) {
			do(r, "GET", "/", "")
			r.Use(observe.RequestID)
		}, "after the router started serving"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if msg := fmt.Sprint(recover()); !strings.Contains(msg, tt.want) {
					t.Fatalf("panic = %q, want %q", msg, tt.want)
				}
			}()
			tt.f(NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)}))
		})
	}
}

func TestPanicRecovered(t *testing.T) {
	r, logs := newTestRouter(t)
	r.Group("/", Public()).GET("/boom", func(context.Context, NoInput) (int, error) { panic("kaboom") })
	rec := do(r, "GET", "/boom", "")
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "kaboom") {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), "kaboom") || !strings.Contains(logs.String(), "request_id") {
		t.Fatalf("panic not logged: %s", logs.String())
	}
}

func text(s string) View {
	return ViewFunc(func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, s)
		return err
	})
}

func layout(content View) View {
	return ViewFunc(func(ctx context.Context, w io.Writer) error {
		io.WriteString(w, "<main>")
		if err := content.Render(ctx, w); err != nil {
			return err
		}
		_, err := io.WriteString(w, "</main>")
		return err
	})
}

type nameIn struct{ Name string }

func (in *nameIn) Bind(r *http.Request) error {
	in.Name = QueryString(r, "name", "world")
	return nil
}

func TestPages(t *testing.T) {
	r, logs := newTestRouter(t)
	p := r.Group("/", Public(), Layout(layout))
	p.GET("/hello", func(ctx context.Context, in nameIn) (View, error) {
		Trigger(ctx, "greeted")
		Trigger(ctx, "counted")
		return text("hello " + in.Name), nil
	})
	p.POST("/save", func(context.Context, NoInput) (View, error) { return Redirect("/hello"), nil })
	p.POST("/form", func(context.Context, NoInput) (View, error) { return WithStatus(text("fix it"), 422), nil })
	p.POST("/evil", func(context.Context, NoInput) (View, error) { return Redirect("//evil.example"), nil })
	p.GET("/missing", func(context.Context, NoInput) (View, error) { return nil, NotFound("<b>gone</b>") })
	p.GET("/broken", func(context.Context, NoInput) (View, error) {
		return ViewFunc(func(context.Context, io.Writer) error { return errors.New("template exploded") }), nil
	})

	t.Run("full page", func(t *testing.T) {
		rec := do(r, "GET", "/hello?name=ann", "")
		if rec.Code != 200 || rec.Body.String() != "<main>hello ann</main>" ||
			rec.Header().Get("Content-Type") != "text/html; charset=utf-8" || rec.Header().Get("Vary") != "HX-Request" {
			t.Fatalf("got %d %v %q", rec.Code, rec.Header(), rec.Body.String())
		}
		if rec.Header().Get("HX-Trigger") != "greeted, counted" {
			t.Fatalf("HX-Trigger = %q", rec.Header().Get("HX-Trigger"))
		}
	})
	t.Run("htmx fragment", func(t *testing.T) {
		rec := do(r, "GET", "/hello", "", "HX-Request", "true")
		if rec.Body.String() != "hello world" {
			t.Fatalf("fragment = %q", rec.Body.String())
		}
	})
	t.Run("status", func(t *testing.T) {
		rec := do(r, "POST", "/form", "")
		if rec.Code != 422 || rec.Body.String() != "<main>fix it</main>" {
			t.Fatalf("got %d %q", rec.Code, rec.Body.String())
		}
	})
	t.Run("redirect", func(t *testing.T) {
		rec := do(r, "POST", "/save", "")
		if rec.Code != 303 || rec.Header().Get("Location") != "/hello" {
			t.Fatalf("got %d %v", rec.Code, rec.Header())
		}
		rec = do(r, "POST", "/save", "", "HX-Request", "true")
		if rec.Code != 200 || rec.Header().Get("HX-Redirect") != "/hello" {
			t.Fatalf("htmx redirect: %d %v", rec.Code, rec.Header())
		}
	})
	t.Run("open redirect refused", func(t *testing.T) {
		rec := do(r, "POST", "/evil", "")
		if rec.Code != 500 || rec.Header().Get("Location") != "" {
			t.Fatalf("got %d %v", rec.Code, rec.Header())
		}
	})
	t.Run("error view escaped in layout", func(t *testing.T) {
		rec := do(r, "GET", "/missing", "")
		body := rec.Body.String()
		if rec.Code != 404 || !strings.HasPrefix(body, "<main>") || strings.Contains(body, "<b>gone") ||
			!strings.Contains(body, "&lt;b&gt;gone") {
			t.Fatalf("got %d %q", rec.Code, body)
		}
		rec = do(r, "GET", "/missing", "", "HX-Request", "true")
		if strings.HasPrefix(rec.Body.String(), "<main>") {
			t.Fatalf("htmx error wrapped in layout: %q", rec.Body.String())
		}
	})
	t.Run("render error", func(t *testing.T) {
		logs.Reset()
		rec := do(r, "GET", "/broken", "")
		if rec.Code != 500 || strings.Contains(rec.Body.String(), "exploded") || !strings.Contains(logs.String(), "exploded") {
			t.Fatalf("got %d %q, logs %s", rec.Code, rec.Body.String(), logs.String())
		}
	})
}

func TestFallbacks(t *testing.T) {
	r, _ := newTestRouter(t)
	api := r.Group("/api/users", Public())
	api.GET("/", func(context.Context, NoInput) ([]user, error) { return nil, nil })
	api.GET("/{id}", func(_ context.Context, in getUser) (user, error) { return user{ID: in.ID}, nil })
	api.DELETE("/{id}", func(context.Context, getUser) (NoContent, error) { return NoContent{}, nil })
	r.Group("/", Public(), Layout(layout)).GET("/", func(context.Context, NoInput) (View, error) { return text("home"), nil })

	tests := []struct {
		name, method, path string
		status             int
		allow              string
		problem            bool
	}{
		{"api unknown path", "GET", "/api/users/1/posts", 404, "", true},
		{"api wrong method", "POST", "/api/users/1", 405, "GET, HEAD, DELETE", true},
		{"api wrong method on prefix", "POST", "/api/users", 405, "GET, HEAD", true},
		{"api prefix with slash", "GET", "/api/users/", 404, "", true},
		{"page unknown path", "GET", "/nope", 404, "", false},
		{"page wrong method", "DELETE", "/", 405, "GET, HEAD", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(r, tt.method, tt.path, "")
			if rec.Code != tt.status || rec.Header().Get("Allow") != tt.allow {
				t.Fatalf("got %d Allow=%q, want %d Allow=%q; body %q",
					rec.Code, rec.Header().Get("Allow"), tt.status, tt.allow, rec.Body.String())
			}
			if tt.problem {
				if p := decodeProblem(t, rec); p.Status != tt.status {
					t.Fatalf("problem = %+v", p)
				}
			} else if !strings.HasPrefix(rec.Body.String(), "<main>") {
				t.Fatalf("page error not rendered in layout: %q", rec.Body.String())
			}
		})
	}
	// Matched routes are untouched.
	if rec := do(r, "GET", "/api/users/7", ""); rec.Code != 200 {
		t.Fatalf("GET /api/users/7 = %d", rec.Code)
	}
	if rec := do(r, "GET", "/api/users", ""); rec.Code != 200 {
		t.Fatalf("GET /api/users = %d (no redirect expected)", rec.Code)
	}
	for _, rt := range r.Routes() {
		if !strings.HasPrefix(rt.Method, "G") && !strings.HasPrefix(rt.Method, "D") {
			t.Fatalf("fallback listed as a route: %+v", rt)
		}
	}
}

func TestLocalPath(t *testing.T) {
	for u, want := range map[string]bool{
		"/": true, "/a?b=c": true, "//evil": false, "/\\evil": false, "http://x": false, "": false, "/a\r\nX: y": false,
	} {
		if localPath(u) != want {
			t.Errorf("localPath(%q) = %v", u, !want)
		}
	}
}

func FuzzQueryHelpers(f *testing.F) {
	for _, s := range []string{"", "1", "-1", "true", "x", "%zz", "a=1&a=2"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		req := httptest.NewRequest("GET", "/", nil)
		req.URL.RawQuery = "v=" + raw
		_ = QueryString(req, "v", "")
		if _, err := QueryInt(req, "v", 0); err != nil {
			if _, ok := errors.AsType[*Error](err); !ok {
				t.Fatalf("QueryInt error %v is not *Error", err)
			}
		}
		_, _ = QueryBool(req, "v", false)
	})
}

func FuzzDecodeJSON(f *testing.F) {
	f.Add([]byte(`{"name":"x"}`))
	f.Add([]byte(`{"name":1}`))
	f.Add([]byte(`{"name":"x"} trailing`))
	f.Fuzz(func(t *testing.T, body []byte) {
		req := httptest.NewRequest("POST", "/", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		var v struct {
			Name string `json:"name"`
		}
		if err := DecodeJSON(req, &v); err != nil {
			if _, ok := errors.AsType[*Error](err); !ok {
				t.Fatalf("DecodeJSON error %v is not *Error", err)
			}
		}
	})
}

// Benchmarks: a typed handler through the router against the same work
// written with net/http alone.

func BenchmarkTypedHandler(b *testing.B) {
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.Group("/api", Public()).GET("/users/{id}", func(_ context.Context, in getUser) (user, error) {
		return user{ID: in.ID, Name: "ann"}, nil
	})
	benchHandler(b, r)
}

func BenchmarkNetHTTP(b *testing.B) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/users/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, err := PathInt(r, "id")
		if err != nil {
			http.Error(w, "bad id", http.StatusBadRequest)
			return
		}
		body, err := json.Marshal(user{ID: id, Name: "ann"})
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		w.Write(append(body, '\n'))
	})
	benchHandler(b, http.MaxBytesHandler(mux, DefaultMaxBodyBytes))
}

func benchHandler(b *testing.B, h http.Handler) {
	req := httptest.NewRequest("GET", "/api/users/42", nil)
	b.ReportAllocs()
	for b.Loop() {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != 200 {
			b.Fatal(rec.Code)
		}
	}
}

// TestJSONEscapesHTML checks that JSON responses, Created and problem
// documents included, cannot close an HTML element if copied into a page.
func TestJSONEscapesHTML(t *testing.T) {
	r := NewRouter(RouterOptions{})
	r.Access(Public())
	payload := `</script><script>alert(1)</script>&`
	r.GET("/plain", func(context.Context, NoInput) (string, error) { return payload, nil })
	r.POST("/created", func(context.Context, NoInput) (Created[string], error) { return Created[string]{Value: payload}, nil })
	r.GET("/problem", func(context.Context, NoInput) (string, error) { return "", BadRequest(payload) })
	for _, req := range []*http.Request{
		httptest.NewRequest("GET", "/plain", nil), httptest.NewRequest("POST", "/created", nil), httptest.NewRequest("GET", "/problem", nil),
	} {
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		body := rec.Body.String()
		if strings.ContainsAny(body, "<>&") || !strings.Contains(body, "\\u003c/script\\u003e") {
			t.Errorf("%s: %s", req.URL.Path, body)
		}
	}
}

// TestProblemEncoding checks the hand-written problem encoder against
// encoding/json/v2.
func TestProblemEncoding(t *testing.T) {
	for _, p := range []problem{
		{Type: "about:blank", Title: "Bad Request", Status: 400},
		{Type: "about:blank", Title: "Unprocessable", Status: 422, Detail: "d<", Code: "c", RequestID: "r",
			Errors: []fieldError{{"a", "m"}, {"b", "n&"}}},
	} {
		want, err := json.Marshal(p, jsonResponse)
		if err != nil {
			t.Fatal(err)
		}
		var got []byte
		if err := marshalJSON(encodeProblem, &p, func(b []byte) error { got = bytes.Clone(b); return nil }); err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want)+"\n" {
			t.Errorf("got  %s\nwant %s", got, want)
		}
	}
}

// codedUser has a codec written the way tenon generate writes them.
type codedUser struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func init() {
	RegisterJSON(JSONCodec[codedUser]{Encode: func(enc *jsontext.Encoder, v *codedUser) error {
		return errors.Join(enc.WriteToken(jsontext.BeginObject),
			enc.WriteToken(jsontext.String("id")), enc.WriteToken(jsontext.Int(v.ID)),
			enc.WriteToken(jsontext.String("name")), enc.WriteToken(jsontext.String(v.Name)),
			enc.WriteToken(jsontext.EndObject))
	}})
}

func BenchmarkTypedHandlerCodec(b *testing.B) {
	r := NewRouter(RouterOptions{Logger: slog.New(slog.DiscardHandler)})
	r.Group("/api", Public()).GET("/users/{id}", func(_ context.Context, in getUser) (codedUser, error) {
		return codedUser{ID: in.ID, Name: "ann"}, nil
	})
	if r.Routes()[0].ReflectJSON {
		b.Fatal("route reflects")
	}
	benchHandler(b, r)
}

// The default error view is a whole HTML document on its own, and a
// fragment inside a layout or for htmx.
func TestDefaultErrorViewInLayout(t *testing.T) {
	r, _ := newTestRouter(t)
	missing := func(context.Context, NoInput) (View, error) { return nil, NotFound("gone") }
	r.Group("/in", Public(), Layout(layout)).GET("/m", missing)
	r.Group("/bare", Public()).GET("/m", missing)

	body := do(r, "GET", "/in/m", "").Body.String()
	if body != "<main><h1>404 Not Found</h1><p>gone</p></main>" {
		t.Errorf("in layout: %q", body)
	}
	body = do(r, "GET", "/bare/m", "", "HX-Request", "true").Body.String()
	if body != "<h1>404 Not Found</h1><p>gone</p>" {
		t.Errorf("htmx: %q", body)
	}
	body = do(r, "GET", "/bare/m", "").Body.String()
	if !strings.HasPrefix(body, "<!doctype html>") || strings.Count(body, "<html>") != 1 {
		t.Errorf("bare: %q", body)
	}
}

// An error view may send the browser elsewhere, such as to the login page
// on a 401; a redirect outside the site is still refused.
func TestErrorViewRedirect(t *testing.T) {
	r, logs := newTestRouter(t)
	g := r.Group("/", Public(), Layout(layout), ErrorView(func(e *Error) View {
		switch e.Status {
		case http.StatusUnauthorized:
			return Redirect("/login")
		case http.StatusForbidden:
			return Redirect("https://evil.example")
		}
		return DefaultErrorView(e)
	}))
	g.GET("/account", func(context.Context, NoInput) (View, error) { return nil, Unauthorized("sign in") })
	g.GET("/admin", func(context.Context, NoInput) (View, error) { return nil, Forbidden("no") })

	rec := do(r, "GET", "/account", "")
	if rec.Code != 303 || rec.Header().Get("Location") != "/login" {
		t.Errorf("redirect: %d %v %q", rec.Code, rec.Header(), rec.Body.String())
	}
	rec = do(r, "GET", "/account", "", "HX-Request", "true")
	if rec.Code != 200 || rec.Header().Get("HX-Redirect") != "/login" {
		t.Errorf("htmx redirect: %d %v", rec.Code, rec.Header())
	}
	logs.Reset()
	rec = do(r, "GET", "/admin", "")
	if rec.Code != 403 || rec.Header().Get("Location") != "" || !strings.Contains(rec.Body.String(), "403 Forbidden") ||
		!strings.Contains(logs.String(), "not a local path") {
		t.Errorf("open redirect: %d %v %q, logs %s", rec.Code, rec.Header(), rec.Body.String(), logs.String())
	}
}
