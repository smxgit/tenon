package forge

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/smxgit/tenon/internal/ci"
)

// fake is a forge holding one release, recording uploads.
type fake struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	release  bool
	assets   []string
	uploads  []string
	auth     string // the header value every request must carry
	header   string
	rename   bool // the forge renames ~ to .
	notFound int
}

func (f *fake) check(r *http.Request) bool {
	if r.Header.Get(f.header) != f.auth {
		f.t.Errorf("%s %s: %s = %q", r.Method, r.URL, f.header, r.Header.Get(f.header))
		return false
	}
	return true
}

func (f *fake) asset(name string) string {
	if f.rename {
		name = strings.ReplaceAll(name, "~", ".")
	}
	f.assets = append(f.assets, name)
	f.uploads = append(f.uploads, name)
	return name
}

func files(t *testing.T, names ...string) []string {
	dir := t.TempDir()
	var out []string
	for _, n := range names {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("content of "+n), 0o644)
		out = append(out, p)
	}
	return out
}

// github serves the GitHub Releases API under /api and uploads under
// /upload, like api.github.com and uploads.github.com.
func fakeGitHub(t *testing.T) *fake {
	f := &fake{t: t, header: "Authorization", auth: "Bearer tok"}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.check(r) {
			http.Error(w, "auth", 401)
			return
		}
		rel := func() map[string]any {
			var as []map[string]any
			for _, a := range f.assets {
				as = append(as, map[string]any{"name": a, "browser_download_url": f.srv.URL + "/dl/" + a})
			}
			return map[string]any{"id": 7, "upload_url": f.srv.URL + "/upload/repos/acme/shop/releases/7/assets{?name,label}", "assets": as}
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/repos/acme/shop/releases/tags/v1.0.0":
			if !f.release {
				http.NotFound(w, r)
				return
			}
			json.MarshalWrite(w, rel())
		case r.Method == "POST" && r.URL.Path == "/api/repos/acme/shop/releases":
			var in map[string]any
			json.UnmarshalRead(r.Body, &in)
			if in["tag_name"] != "v1.0.0" || in["prerelease"] != false {
				t.Errorf("create %v", in)
			}
			f.release = true
			w.WriteHeader(201)
			json.MarshalWrite(w, rel())
		case r.Method == "POST" && r.URL.Path == "/upload/repos/acme/shop/releases/7/assets":
			b, _ := io.ReadAll(r.Body)
			name := r.URL.Query().Get("name")
			if string(b) != "content of "+name || r.ContentLength != int64(len(b)) {
				t.Errorf("upload %s: %q", name, b)
			}
			name = f.asset(name)
			w.WriteHeader(201)
			json.MarshalWrite(w, map[string]any{"name": name, "browser_download_url": f.srv.URL + "/dl/" + name})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func fakeForgejo(t *testing.T) *fake {
	f := &fake{t: t, header: "Authorization", auth: "token tok"}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.check(r) {
			http.Error(w, "auth", 401)
			return
		}
		rel := func() map[string]any {
			var as []map[string]any
			for _, a := range f.assets {
				as = append(as, map[string]any{"name": a, "browser_download_url": f.srv.URL + "/dl/" + a})
			}
			return map[string]any{"id": 3, "assets": as}
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/repos/sam/demo/releases/tags/v1.0.0":
			if !f.release {
				http.NotFound(w, r)
				return
			}
			json.MarshalWrite(w, rel())
		case r.Method == "POST" && r.URL.Path == "/api/v1/repos/sam/demo/releases":
			f.release = true
			w.WriteHeader(201)
			json.MarshalWrite(w, rel())
		case r.Method == "POST" && r.URL.Path == "/api/v1/repos/sam/demo/releases/3/assets":
			file, hdr, err := r.FormFile("attachment")
			if err != nil {
				t.Errorf("attachment: %v", err)
				http.Error(w, "bad", 400)
				return
			}
			b, _ := io.ReadAll(file)
			name := r.URL.Query().Get("name")
			if string(b) != "content of "+name || hdr.Filename != name {
				t.Errorf("upload %s (%s): %q", name, hdr.Filename, b)
			}
			name = f.asset(name)
			w.WriteHeader(201)
			json.MarshalWrite(w, map[string]any{"name": name, "browser_download_url": f.srv.URL + "/dl/" + name})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func fakeGitLab(t *testing.T) *fake {
	f := &fake{t: t, header: "JOB-TOKEN", auth: "tok"}
	var links []map[string]any
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if !f.check(r) {
			http.Error(w, "auth", 401)
			return
		}
		pkg := "/api/v4/projects/42/packages/generic/shop/v1.0.0/"
		switch {
		case r.Method == "PUT" && strings.HasPrefix(r.URL.Path, pkg):
			name := strings.TrimPrefix(r.URL.Path, pkg)
			b, _ := io.ReadAll(r.Body)
			if string(b) != "content of "+name {
				t.Errorf("upload %s: %q", name, b)
			}
			f.uploads = append(f.uploads, name)
			w.WriteHeader(201)
			fmt.Fprint(w, `{"message":"201 Created"}`)
		case r.Method == "GET" && r.URL.Path == "/api/v4/projects/42/releases/v1.0.0":
			if !f.release {
				http.NotFound(w, r)
				return
			}
			json.MarshalWrite(w, map[string]any{"tag_name": "v1.0.0", "assets": map[string]any{"links": links}})
		case r.Method == "POST" && r.URL.Path == "/api/v4/projects/42/releases":
			var in struct {
				Tag    string `json:"tag_name"`
				Assets struct {
					Links []map[string]any `json:"links"`
				} `json:"assets"`
			}
			json.UnmarshalRead(r.Body, &in, json.RejectUnknownMembers(false))
			if in.Tag != "v1.0.0" {
				t.Errorf("create %+v", in)
			}
			links = append(links, in.Assets.Links...)
			f.release = true
			w.WriteHeader(201)
			fmt.Fprint(w, `{}`)
		case r.Method == "POST" && r.URL.Path == "/api/v4/projects/42/releases/v1.0.0/assets/links":
			var l map[string]any
			json.UnmarshalRead(r.Body, &l)
			if l["link_type"] != "package" || !strings.HasSuffix(l["url"].(string), pkg+l["name"].(string)) {
				t.Errorf("link %v", l)
			}
			links = append(links, l)
			w.WriteHeader(201)
			fmt.Fprint(w, `{}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func TestPublish(t *testing.T) {
	for _, c := range []struct {
		name string
		srv  func(*testing.T) *fake
		env  func(url string) ci.Env
	}{
		{"github", fakeGitHub, func(u string) ci.Env {
			return ci.Env{Platform: "github", Repository: "acme/shop", APIURL: u + "/api", ServerURL: u, Token: "tok"}
		}},
		{"forgejo", fakeForgejo, func(u string) ci.Env {
			return ci.Env{Platform: "forgejo", Repository: "sam/demo", APIURL: u + "/api/v1", ServerURL: u, Token: "tok"}
		}},
		{"gitlab", fakeGitLab, func(u string) ci.Env {
			return ci.Env{Platform: "gitlab", Repository: "acme/shop", ProjectID: "42", APIURL: u + "/api/v4", ServerURL: u, Token: "tok"}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := c.srv(t)
			p, err := For(c.env(f.srv.URL), "shop", f.srv.Client())
			if err != nil || p == nil {
				t.Fatalf("For: %v, %v", p, err)
			}
			fs := files(t, "shop_1.0.0_linux_amd64.tar.gz", "SHA256SUMS", "shop_1.0.0_amd64.deb")
			urls, err := p.Publish(context.Background(), Release{Tag: "v1.0.0", Name: "v1.0.0", Files: fs[:2]})
			if err != nil || len(urls) != 2 {
				t.Fatalf("first publish: %q, %v", urls, err)
			}
			if _, err := p.Publish(context.Background(), Release{Tag: "v1.0.0", Name: "v1.0.0", Files: fs}); err != nil {
				t.Fatal(err)
			}
			want := []string{"shop_1.0.0_linux_amd64.tar.gz", "SHA256SUMS", "shop_1.0.0_amd64.deb"}
			if !slices.Equal(f.uploads, want) {
				t.Errorf("uploads %q, want %q", f.uploads, want)
			}
		})
	}
}

func TestPublishRenamed(t *testing.T) {
	f := fakeGitHub(t)
	f.rename = true
	p, _ := For(ci.Env{Platform: "github", Repository: "acme/shop", APIURL: f.srv.URL + "/api", Token: "tok"}, "shop", f.srv.Client())
	_, err := p.Publish(context.Background(), Release{Tag: "v1.0.0", Files: files(t, "shop_1.0.0~rc.1_amd64.deb")})
	if err == nil || !strings.Contains(err.Error(), "shop_1.0.0~rc.1_amd64.deb") || !strings.Contains(err.Error(), "shop_1.0.0.rc.1_amd64.deb") {
		t.Errorf("renamed asset: %v", err)
	}
}

func TestUploadHostChecked(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the token went to another host: %s %s", r.Method, r.URL)
	}))
	defer other.Close()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(201)
		json.MarshalWrite(w, map[string]any{"id": 1, "upload_url": other.URL + "/assets{?name}"})
	}))
	defer api.Close()
	p, _ := For(ci.Env{Platform: "github", Repository: "a/b", APIURL: api.URL, Token: "tok"}, "b", api.Client())
	if _, err := p.Publish(context.Background(), Release{Tag: "v1.0.0", Files: files(t, "x")}); err == nil || !strings.Contains(err.Error(), "host") {
		t.Errorf("upload to another host: %v", err)
	}
}

func TestFor(t *testing.T) {
	for _, e := range []ci.Env{{}, {Platform: "jenkins", Token: "x"}, {Platform: "github"}} {
		if p, err := For(e, "shop", nil); p != nil || err != nil {
			t.Errorf("For(%+v) = %v, %v", e, p, err)
		}
	}
}

func TestPublishReplacesBrokenAsset(t *testing.T) {
	var calls []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == "GET":
			json.MarshalWrite(w, map[string]any{"id": 7, "upload_url": srv.URL + "/up{?name}",
				"assets": []map[string]any{{"id": 9, "name": "x", "state": "starter", "browser_download_url": "u"}}})
		case r.Method == "DELETE" && r.URL.Path == "/repos/a/b/releases/assets/9":
			w.WriteHeader(204)
		case r.Method == "POST" && r.URL.Path == "/up":
			w.WriteHeader(201)
			json.MarshalWrite(w, map[string]any{"name": "x", "browser_download_url": "u2", "state": "uploaded"})
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
		}
	}))
	defer srv.Close()
	p, _ := For(ci.Env{Platform: "github", Repository: "a/b", APIURL: srv.URL, Token: "tok"}, "b", srv.Client())
	urls, err := p.Publish(context.Background(), Release{Tag: "v1.0.0", Files: files(t, "x")})
	if err != nil || len(urls) != 1 || urls[0] != "u2" {
		t.Fatalf("%q, %v; calls %q", urls, err, calls)
	}
	if !slices.Contains(calls, "DELETE /repos/a/b/releases/assets/9") {
		t.Errorf("the broken asset was not deleted: %q", calls)
	}
}
