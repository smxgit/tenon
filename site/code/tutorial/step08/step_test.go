package main

import (
	"bytes"
	"image"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/smxgit/tenon/site/code/tutorial/tutorialtest"
)

// What step 8's page says: a book can have a cover, shown in the list;
// a file that is not an image is refused.
func TestCover(t *testing.T) {
	dir := t.TempDir()
	base := tutorialtest.Start(t, wire, assets,
		"datasource.url=sqlite:"+filepath.Join(dir, "b.db"), "files.dir="+filepath.Join(dir, "files"))
	ada := tutorialtest.NewBrowser(t)
	if code, _, body := ada.Post(t, base+"/signup", url.Values{"email": {"ada@example.com"}, "password": {"correct horse battery"}}); code != 303 {
		t.Fatalf("sign up = %d:\n%s", code, body)
	}
	if _, body := ada.Get(t, base+"/"); !strings.Contains(body, `enctype="multipart/form-data"`) || !strings.Contains(body, `name="cover"`) {
		t.Fatalf("the form has no cover field:\n%s", body)
	}
	var img bytes.Buffer
	png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 3)))
	book := url.Values{"title": {"Dune"}, "author": {"Frank Herbert"}, "year": {"1965"}}
	code, _, body := ada.PostMultipart(t, base+"/books", book, []tutorialtest.File{{Field: "cover", Name: "dune.png", Content: img.Bytes()}})
	if code != 303 {
		t.Fatalf("add with a cover = %d:\n%s", code, body)
	}
	_, body = ada.Get(t, base+"/")
	src := regexp.MustCompile(`<img src="(/files/[^"]+)"`).FindStringSubmatch(body)
	if src == nil {
		t.Fatalf("no cover in the list:\n%s", body)
	}
	resp, got := ada.Response(t, base+src[1])
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !bytes.Equal(got, img.Bytes()) {
		t.Errorf("GET %s = %d %q", src[1], resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	// A book without a cover is fine.
	if code, _, body := ada.PostMultipart(t, base+"/books", url.Values{"title": {"Emma"}, "author": {"Jane Austen"}, "year": {"1815"}}, nil); code != 303 {
		t.Errorf("add without a cover = %d:\n%s", code, body)
	}
	// A text file called .png is refused, from its content.
	code, _, body = ada.PostMultipart(t, base+"/books", book, []tutorialtest.File{{Field: "cover", Name: "fake.png", Content: []byte("not an image at all")}})
	if code != 422 || !strings.Contains(body, "cover") {
		t.Errorf("a text cover = %d:\n%s", code, body)
	}
	// Deleting the book deletes its cover.
	del := regexp.MustCompile(`action="(/books/\d+/delete)"`).FindAllStringSubmatch(body+mustGet(t, ada, base+"/"), -1)
	for _, d := range del {
		ada.Post(t, base+d[1], nil)
	}
	if resp, _ := ada.Response(t, base+src[1]); resp.StatusCode != 404 {
		t.Errorf("the cover is still served after the book was deleted: %d", resp.StatusCode)
	}
	if _, err := os.Stat("data"); err == nil {
		t.Error("files written in the package")
	}
}

func mustGet(t *testing.T, b *tutorialtest.Browser, url string) string {
	t.Helper()
	_, body := b.Get(t, url)
	return body
}
