package pkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"strings"
	"testing"
)

func TestAPK(t *testing.T) {
	var a, b bytes.Buffer
	if err := APK(&a, meta(), []byte("binary")); err != nil {
		t.Fatal(err)
	}
	if err := APK(&b, meta(), []byte("binary")); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatalf("two writes differ (%v)", err)
	}
	r := bytes.NewReader(a.Bytes())
	zr, err := gzip.NewReader(r)
	if err != nil {
		t.Fatal(err)
	}
	zr.Multistream(false)
	control, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	data := a.Bytes()[a.Len()-r.Len():]
	if bytes.Count(control, make([]byte, 1024)) > 0 && bytes.HasSuffix(control, make([]byte, 1024)) {
		t.Error("the control tar has end-of-archive blocks")
	}
	tr := tar.NewReader(bytes.NewReader(control))
	ctl := map[string]string{}
	var first string
	for {
		h, err := tr.Next()
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = h.Name
		}
		body, _ := io.ReadAll(tr)
		ctl[h.Name] = string(body)
	}
	if first != ".PKGINFO" {
		t.Errorf("first control entry %q", first)
	}
	sum := sha256.Sum256(data)
	for _, want := range []string{"pkgname = shop\n", "pkgver = 1.2.0-r0\n", "arch = x86_64\n", "builddate = 1765000000\n",
		"license = Apache-2.0\n", "datahash = " + hex.EncodeToString(sum[:]) + "\n"} {
		if !strings.Contains(ctl[".PKGINFO"], want) {
			t.Errorf(".PKGINFO lacks %q:\n%s", want, ctl[".PKGINFO"])
		}
	}
	if !strings.Contains(ctl[".pre-install"], "adduser -S") || ctl[".post-install"] == "" || ctl[".pre-deinstall"] == "" {
		t.Errorf("scripts: %v", ctl)
	}
	dz, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	dt := tar.NewReader(dz)
	seen := map[string]bool{}
	for {
		h, err := dt.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen[h.Name] = true
		body, _ := io.ReadAll(dt)
		if h.Typeflag == tar.TypeReg {
			s := sha1.Sum(body)
			if h.PAXRecords["APK-TOOLS.checksum.SHA1"] != hex.EncodeToString(s[:]) {
				t.Errorf("%s: checksum %q", h.Name, h.PAXRecords["APK-TOOLS.checksum.SHA1"])
			}
		}
	}
	for _, want := range []string{"usr/bin/shop", "etc/init.d/shop", "etc/shop/shop.env", "var/lib/shop/", "usr/bin/"} {
		if !seen[want] {
			t.Errorf("data lacks %s: %v", want, seen)
		}
	}
}
