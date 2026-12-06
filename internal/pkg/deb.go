package pkg

import (
	"bytes"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/smxgit/tenon/internal/release"
)

// Deb writes the deb package of a binary: an ar archive of
// debian-binary, control.tar.gz and data.tar.gz.
func Deb(w io.Writer, m Meta, binary []byte) error {
	version, err := Version("deb", m.Version)
	if err != nil {
		return err
	}
	arch, ok := Arch("deb", m.Target)
	if !ok {
		return fmt.Errorf("deb: no package for %s", m.Target)
	}
	files := Contents(m, "deb", binary)
	var size int64
	var sums []string
	for _, f := range files {
		if !f.Mode.IsDir() {
			size += int64(len(f.Data))
			sum := md5.Sum(f.Data)
			sums = append(sums, hex.EncodeToString(sum[:])+"  "+f.Name+"\n")
		}
	}
	slices.Sort(sums)
	var control strings.Builder
	fmt.Fprintf(&control, "Package: %s\nVersion: %s\nArchitecture: %s\nMaintainer: %s\nInstalled-Size: %d\nSection: misc\nPriority: optional\n",
		m.Package(), version, arch, oneLine(m.Maintainer), (size+1023)/1024)
	if m.Homepage != "" {
		fmt.Fprintf(&control, "Homepage: %s\n", oneLine(m.Homepage))
	}
	fmt.Fprintf(&control, "Description: %s\n", oneLine(m.Description))
	ctl := []release.File{
		{Name: "control", Mode: 0o644, Data: []byte(control.String())},
		{Name: "md5sums", Mode: 0o644, Data: []byte(strings.Join(sums, ""))},
		{Name: "conffiles", Mode: 0o644, Data: []byte("/" + envPath(m) + "\n")},
	}
	for name, script := range Scripts(m, "deb") {
		ctl = append(ctl, release.File{Name: name, Mode: 0o755, Data: script})
	}
	var ctlGz, dataGz bytes.Buffer
	if err := writeTarGz(&ctlGz, ctl, m.Mtime, tarOptions{prefix: "./", parents: true, trailer: true}); err != nil {
		return err
	}
	if err := writeTarGz(&dataGz, files, m.Mtime, tarOptions{prefix: "./", parents: true, trailer: true}); err != nil {
		return err
	}
	return writeAr(w, m.Mtime,
		member{"debian-binary", []byte("2.0\n")},
		member{"control.tar.gz", ctlGz.Bytes()},
		member{"data.tar.gz", dataGz.Bytes()})
}
