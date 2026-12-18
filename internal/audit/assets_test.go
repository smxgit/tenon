package audit

import (
	"context"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestReadAssetsLock(t *testing.T) {
	b, err := os.ReadFile("../../assets.lock")
	if err != nil {
		t.Fatal(err)
	}
	as, err := ReadAssetsLock(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(as) != 2 || as[1].File != "internal/assets/htmx/hx-sse.min.js" || as[0] != (Asset{Name: "htmx.org", Ecosystem: "npm", Version: "4.0.2", File: "internal/assets/htmx/htmx.min.js",
		SHA256: "fd25ba3fe5e44768756f23862a6daa4f928192199a121e825e882e719bc8aabd", License: "0BSD"}) {
		t.Errorf("%+v", as)
	}
	for _, bad := range []string{"assets: 3\n", "assets:\n  - name: x\n    version: 1\n", "other: 1\n", "assets:\n  - [a]\n"} {
		if _, err := ReadAssetsLock([]byte(bad)); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
}

func FuzzReadAssetsLock(f *testing.F) {
	b, _ := os.ReadFile("../../assets.lock")
	f.Add(b)
	f.Fuzz(func(t *testing.T, b []byte) { ReadAssetsLock(b) })
}

func TestLockedAssets(t *testing.T) {
	// The cases module requires Tenon through a replace: its assets count.
	as, err := LockedAssets(context.Background(), "testdata/cases")
	if err != nil {
		t.Fatal(err)
	}
	// htmx.min.js and hx-sse.min.js.
	if len(as) != 2 || as[0].Name != "htmx.org" || !strings.HasSuffix(as[0].File, "internal/assets/htmx/htmx.min.js") ||
		!strings.HasSuffix(as[1].File, "internal/assets/htmx/hx-sse.min.js") {
		t.Errorf("%+v", as)
	}
	// Tenon itself: its own assets.lock, once.
	as, err = LockedAssets(context.Background(), "../..")
	if err != nil || len(as) != 2 {
		t.Errorf("%+v %v", as, err)
	}
}

func TestAssets(t *testing.T) {
	var got struct {
		Queries []struct {
			Package struct {
				Name      string `json:"name"`
				Ecosystem string `json:"ecosystem"`
			} `json:"package"`
			Version string `json:"version"`
		} `json:"queries"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/querybatch" {
			http.Error(w, "no", http.StatusNotFound)
			return
		}
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &got); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"results":[{"vulns":[{"id":"GHSA-xxxx-yyyy-zzzz","modified":"2026-01-01T00:00:00Z"}]},{}]}`)
	}))
	defer srv.Close()
	as := []Asset{{Name: "htmx.org", Ecosystem: "npm", Version: "4.0.2", File: "a.js"}, {Name: "x", Ecosystem: "npm", Version: "1.0.0"}}
	fs, err := Assets(context.Background(), srv.Client(), srv.URL, as)
	if err != nil {
		t.Fatal(err)
	}
	if q := got.Queries; len(q) != 2 || q[0].Package.Name != "htmx.org" || q[0].Package.Ecosystem != "npm" || q[0].Version != "4.0.2" {
		t.Errorf("queries %+v", q)
	}
	if len(fs) != 1 || fs[0].Rule != "GHSA-xxxx-yyyy-zzzz" || !fs[0].Blocking || fs[0].Check != "assets" || !strings.Contains(fs[0].Message, "htmx.org 4.0.2") {
		t.Errorf("findings %+v", fs)
	}
	if _, err := Assets(context.Background(), srv.Client(), srv.URL+"/down", as); err == nil {
		t.Error("404: no error")
	}
}
