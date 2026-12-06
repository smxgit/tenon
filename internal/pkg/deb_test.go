package pkg

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

func TestDeb(t *testing.T) {
	var a, b bytes.Buffer
	if err := Deb(&a, meta(), []byte("binary")); err != nil {
		t.Fatal(err)
	}
	if err := Deb(&b, meta(), []byte("binary")); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatalf("two writes differ (%v)", err)
	}
	names, m := readAr(t, a.Bytes())
	if strings.Join(names, ",") != "debian-binary,control.tar.gz,data.tar.gz" || string(m["debian-binary"]) != "2.0\n" {
		t.Fatalf("members %q", names)
	}
	control := readTarGz(t, m["control.tar.gz"])
	ctl := control["./control"].PAXRecords["data"]
	for _, want := range []string{"Package: shop\n", "Version: 1.2.0\n", "Architecture: amd64\n", "Maintainer: Acme <ops@acme.example>\n",
		"Homepage: https://acme.example\n", "Description: The shop\n"} {
		if !strings.Contains(ctl, want) {
			t.Errorf("control lacks %q:\n%s", want, ctl)
		}
	}
	if got := control["./conffiles"].PAXRecords["data"]; got != "/etc/shop/shop.env\n" {
		t.Errorf("conffiles %q", got)
	}
	for _, s := range []string{"./preinst", "./postinst", "./prerm"} {
		if h := control[s]; h == nil || h.Mode != 0o755 {
			t.Errorf("%s: %+v", s, h)
		}
	}
	data := readTarGz(t, m["data.tar.gz"])
	for _, dir := range []string{"./", "./usr/", "./usr/bin/", "./etc/shop/", "./var/lib/shop/", "./usr/lib/systemd/system/"} {
		if data[dir] == nil {
			t.Errorf("data lacks %s", dir)
		}
	}
	bin := data["./usr/bin/shop"]
	if bin == nil || bin.Mode != 0o755 || bin.PAXRecords["data"] != "binary" || bin.Uid != 0 {
		t.Fatalf("binary: %+v", bin)
	}
	sum := md5.Sum([]byte("binary"))
	if md5s := control["./md5sums"].PAXRecords["data"]; !strings.Contains(md5s, hex.EncodeToString(sum[:])+"  usr/bin/shop\n") {
		t.Errorf("md5sums:\n%s", md5s)
	}
	var total int64
	for _, h := range data {
		total += h.Size
	}
	if want := fmt.Sprintf("Installed-Size: %d\n", (total+1023)/1024); !strings.Contains(ctl, want) {
		t.Errorf("control lacks %q", want)
	}
	if env := data["./etc/shop/shop.env"]; env == nil || env.Mode != 0o640 {
		t.Errorf("env file %+v", env)
	}
}
