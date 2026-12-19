package main

import (
	"bytes"
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/sitetest"
)

// png is the start of a PNG file: enough for its type to be detected.
var png = append([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"), make([]byte, 64)...)

func start(t *testing.T) string {
	t.Helper()
	app, err := sitetest.Launch(t, wire, sitetest.Options{Keys: []string{"files.dir=" + filepath.Join(t.TempDir(), "files")}})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL
}

func as(t *testing.T, base, id string) *sitetest.Browser {
	b := sitetest.NewBrowser(t)
	if id != "" {
		if r := b.Send(t, "POST", base+"/demo-login", "application/json", `{"id":"`+id+`"}`); r.Status != 204 {
			t.Fatalf("demo login = %d", r.Status)
		}
	}
	return b
}

func upload(t *testing.T, b *sitetest.Browser, base, name string, content []byte) (int, string) {
	code, _, body := b.PostMultipart(t, base+"/products/1/photo", url.Values{}, []sitetest.File{{Field: "photo", Name: name, Content: content}})
	return code, body
}

// A photo is stored in the public zone and served with a long cache and
// headers that keep a browser from running it.
func TestPublicPhoto(t *testing.T) {
	base := start(t)
	b := as(t, base, "1")
	code, body := upload(t, b, base, "tea.png", png)
	var p Photo
	json.Unmarshal([]byte(body), &p)
	if code != 200 || !strings.HasPrefix(p.URL, "/files/") || !strings.HasSuffix(p.URL, ".png") || strings.Contains(p.URL, "tea") {
		t.Fatalf("upload = %d %s", code, body)
	}
	r := sitetest.Send(t, "GET", base+p.URL, "", "") // anyone: the public zone has no access rule
	for k, v := range map[string]string{
		"Content-Type":            "image/png",
		"Cache-Control":           "public, max-age=31536000, immutable",
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "default-src 'none'; sandbox",
	} {
		if got := r.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	if r.Status != 200 || !bytes.Equal([]byte(r.Body), png) {
		t.Errorf("GET = %d, %d bytes", r.Status, len(r.Body))
	}
	if code, _ := b.Get(t, base+"/files/../main.go"); code == 200 {
		t.Error("a path outside the zone was served")
	}
	// Deleted: gone.
	if r := b.Send(t, "DELETE", base+"/products/1/photo", "", ""); r.Status != 204 {
		t.Errorf("delete = %d", r.Status)
	}
	if r := sitetest.Send(t, "GET", base+p.URL, "", ""); r.Status != 404 {
		t.Errorf("after delete = %d", r.Status)
	}
}

// The type comes from the content, not the name: HTML named .png is
// refused; so is a file over maxsize.
func TestUploadRules(t *testing.T) {
	base := start(t)
	b := as(t, base, "1")
	if code, body := upload(t, b, base, "x.png", []byte("<html><script>alert(1)</script>")); code != 422 || !strings.Contains(body, "this type of file is not accepted") {
		t.Errorf("HTML named .png = %d %s", code, body)
	}
	big := append(append([]byte{}, png...), make([]byte, 2<<20)...)
	if code, body := upload(t, b, base, "big.png", big); code != 422 || !strings.Contains(body, "must be at most 2 MB") {
		t.Errorf("over maxsize = %d %s", code, body)
	}
	if code, body := upload(t, b, base, "", nil); code != 422 {
		t.Errorf("no file = %d %s", code, body)
	}
}

// A private invoice is sent to its owner only, as an attachment, never
// cached; anyone else gets the same 404 as for a missing one.
func TestPrivateInvoice(t *testing.T) {
	base := start(t)
	owner := as(t, base, "1")
	if r := owner.Send(t, "POST", base+"/orders/7/invoice", "", ""); r.Status != 204 {
		t.Fatalf("make = %d %s", r.Status, r.Body)
	}
	r := owner.Send(t, "GET", base+"/orders/7/invoice", "", "")
	if r.Status != 200 || r.Body != "order,total\n7,42.00\n" ||
		r.Header.Get("Content-Disposition") != `attachment; filename=invoice-7.csv` ||
		r.Header.Get("Cache-Control") != "private, no-store" ||
		!strings.HasPrefix(r.Header.Get("Content-Type"), "text/csv") {
		t.Errorf("owner = %d %q %v", r.Status, r.Body, r.Header)
	}
	other := as(t, base, "2").Send(t, "GET", base+"/orders/7/invoice", "", "")
	missing := owner.Send(t, "GET", base+"/orders/8/invoice", "", "")
	if other.Status != 404 || missing.Status != 404 {
		t.Errorf("other user = %d, missing = %d", other.Status, missing.Status)
	}
	if r := as(t, base, "").Send(t, "GET", base+"/orders/7/invoice", "", ""); r.Status != 401 {
		t.Errorf("anonymous = %d", r.Status)
	}
}
