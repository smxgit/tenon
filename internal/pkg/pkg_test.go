package pkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/project"
)

var amd64 = project.Target{OS: "linux", Arch: "amd64"}

func meta() Meta {
	return Meta{Name: "shop", Version: "v1.2.0", Target: amd64, Maintainer: "Acme <ops@acme.example>",
		Description: "The shop", License: "Apache-2.0", Homepage: "https://acme.example", Service: true,
		Mtime: time.Unix(1765000000, 0)}
}

func TestVersion(t *testing.T) {
	for _, c := range []struct{ format, tag, want string }{
		{"deb", "v1.2.0", "1.2.0"},
		{"rpm", "v1.2.0", "1.2.0"},
		{"apk", "v1.2.0", "1.2.0"},
		{"deb", "v1.2.0-rc.1", "1.2.0~rc.1"},
		{"rpm", "v1.2.0-rc.1", "1.2.0~rc.1"},
		{"apk", "v1.2.0-rc.1", "1.2.0_rc1"},
		{"apk", "v2.0.0-beta", "2.0.0_beta"},
		{"deb", "v0.0.0-20261206083212-5c8df07a0dc8", "0.0.0~20261206083212.5c8df07a0dc8"},
		{"apk", "v1.2.0-foo.1", ""},
		{"deb", "v1.2.0+meta", ""},
		{"rpm", "1.2", ""},
		{"deb", "vx.y", ""},
	} {
		got, err := Version(c.format, c.tag)
		if c.want == "" {
			if err == nil {
				t.Errorf("Version(%s, %s) = %q, want an error", c.format, c.tag, got)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("Version(%s, %s) = %q, %v, want %q", c.format, c.tag, got, err, c.want)
		}
	}
}

func FuzzVersion(f *testing.F) {
	for _, s := range []string{"v1.2.0", "v1.2.0-rc.1", "v0.0.0-2026-ab", "v1+x", "v"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, tag string) {
		for _, format := range []string{"deb", "rpm", "apk"} {
			v, err := Version(format, tag)
			if err == nil && (v == "" || strings.ContainsAny(v, "- /\n")) {
				t.Errorf("Version(%s, %q) = %q", format, tag, v)
			}
		}
	})
}

func TestArch(t *testing.T) {
	for _, c := range []struct {
		t             project.Target
		deb, rpm, apk string
	}{
		{amd64, "amd64", "x86_64", "x86_64"},
		{project.Target{OS: "linux", Arch: "arm64"}, "arm64", "aarch64", "aarch64"},
		{project.Target{OS: "linux", Arch: "arm", Variant: "v7"}, "armhf", "armv7hl", "armv7"},
		{project.Target{OS: "linux", Arch: "386"}, "i386", "i686", "x86"},
	} {
		for format, want := range map[string]string{"deb": c.deb, "rpm": c.rpm, "apk": c.apk} {
			if got, ok := Arch(format, c.t); !ok || got != want {
				t.Errorf("Arch(%s, %s) = %q, %v", format, c.t, got, ok)
			}
		}
	}
	for _, bad := range []project.Target{{OS: "linux", Arch: "riscv64"}, {OS: "linux", Arch: "arm", Variant: "v6"}, {OS: "darwin", Arch: "arm64"}} {
		if _, ok := Arch("deb", bad); ok {
			t.Errorf("Arch(deb, %s) is packageable", bad)
		}
	}
}

func TestUnit(t *testing.T) {
	u := string(Unit(meta(), "/usr/bin/shop"))
	for _, want := range []string{"User=shop\n", "Group=shop\n", "ProtectSystem=strict\n", "NoNewPrivileges=yes\n",
		"ReadWritePaths=/var/lib/shop\n", "EnvironmentFile=-/etc/shop/shop.env\n", "WorkingDirectory=/var/lib/shop\n",
		"Environment=TENON_PROFILE=prod\n", "ExecStart=/usr/bin/shop\n", "WantedBy=multi-user.target\n"} {
		if !strings.Contains(u, want) {
			t.Errorf("unit lacks %q:\n%s", want, u)
		}
	}
	if o := string(OpenRC(meta())); !strings.HasPrefix(o, "#!/sbin/openrc-run\n") || !strings.Contains(o, `command_user="shop:shop"`) {
		t.Errorf("OpenRC:\n%s", o)
	}
}

func TestContentsAndScripts(t *testing.T) {
	m := meta()
	m.Name = "My_Shop"
	if got := FileName("deb", m, "1.2.0", "amd64"); got != "my-shop_1.2.0_amd64.deb" {
		t.Errorf("deb name %q", got)
	}
	if got := FileName("rpm", m, "1.2.0", "x86_64"); got != "my-shop-1.2.0-1.x86_64.rpm" {
		t.Errorf("rpm name %q", got)
	}
	if got := FileName("apk", m, "1.2.0", "x86_64"); got != "my-shop-1.2.0-r0.x86_64.apk" {
		t.Errorf("apk name %q", got)
	}
	names := map[string]bool{}
	for _, f := range Contents(m, "deb", []byte("bin")) {
		names[f.Name] = true
	}
	for _, want := range []string{"usr/bin/My_Shop", "etc/my-shop/my-shop.env", "var/lib/my-shop", "usr/lib/systemd/system/my-shop.service"} {
		if !names[want] {
			t.Errorf("deb contents lack %s: %v", want, names)
		}
	}
	for _, f := range Contents(meta(), "apk", nil) {
		if strings.HasPrefix(f.Name, "usr/lib/systemd") {
			t.Error("the apk has a systemd unit")
		}
	}
	s := Scripts(meta(), "deb")
	if !strings.Contains(string(s["preinst"]), "useradd") || !strings.Contains(string(s["prerm"]), `"$1" = remove`) {
		t.Errorf("deb scripts: %q", s)
	}
	if s := Scripts(meta(), "rpm"); !strings.Contains(string(s["preun"]), `"$1" -eq 0`) {
		t.Errorf("rpm scripts: %q", s)
	}
	if s := Scripts(meta(), "apk"); !strings.Contains(string(s[".pre-install"]), "adduser -S") {
		t.Errorf("apk scripts: %q", s)
	}
}

// readAr reads an ar archive as dpkg writes it.
func readAr(t *testing.T, b []byte) (names []string, members map[string][]byte) {
	t.Helper()
	if !bytes.HasPrefix(b, []byte("!<arch>\n")) {
		t.Fatal("no ar magic")
	}
	members = map[string][]byte{}
	b = b[8:]
	for len(b) > 0 {
		if len(b) < 60 || string(b[58:60]) != "`\n" {
			t.Fatalf("bad ar header %q", b[:min(60, len(b))])
		}
		name := strings.TrimRight(string(b[:16]), " /")
		var size int
		for _, c := range strings.TrimSpace(string(b[48:58])) {
			size = size*10 + int(c-'0')
		}
		if strings.TrimSpace(string(b[16:28])) != "1765000000" || strings.TrimSpace(string(b[40:48])) != "100644" {
			t.Errorf("member %s: header %q", name, b[:60])
		}
		names = append(names, name)
		members[name] = b[60 : 60+size]
		b = b[60+size+size%2:]
	}
	return names, members
}

// readTarGz reads the regular files and directories of a tar.gz.
func readTarGz(t *testing.T, b []byte) map[string]*tar.Header {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*tar.Header{}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(tr)
		h.PAXRecords = map[string]string{"data": string(data)}
		out[h.Name] = h
	}
}

func TestScriptsUpgrade(t *testing.T) {
	apk := Scripts(meta(), "apk")
	if up := string(apk[".post-upgrade"]); !strings.Contains(up, "chown shop:shop /var/lib/shop") || !strings.Contains(up, "--ifstarted restart") {
		t.Errorf("apk .post-upgrade: %q", up)
	}
	if post := string(Scripts(meta(), "deb")["postinst"]); !strings.Contains(post, "try-restart shop.service") || !strings.Contains(post, `-n "$2"`) {
		t.Errorf("deb postinst: %q", post)
	}
	if post := string(Scripts(meta(), "rpm")["postin"]); !strings.Contains(post, "try-restart shop.service") || !strings.Contains(post, `"$1" -ge 2`) {
		t.Errorf("rpm postin: %q", post)
	}
}

func TestStopTimeout(t *testing.T) {
	if u := string(Unit(meta(), "/usr/bin/shop")); !strings.Contains(u, "TimeoutStopSec=70\n") {
		t.Errorf("unit:\n%s", u)
	}
	if o := string(OpenRC(meta())); !strings.Contains(o, `retry="TERM/70/KILL/5"`) {
		t.Errorf("OpenRC:\n%s", o)
	}
}
