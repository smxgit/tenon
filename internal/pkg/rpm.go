package pkg

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/smxgit/tenon/internal/release"
)

// rpm header data types.
const (
	rpmInt16       = 3
	rpmInt32       = 4
	rpmString      = 6
	rpmBin         = 7
	rpmStringArray = 8
	rpmI18NString  = 9
)

// rpmEntry is a tag of an rpm header and its encoded value.
type rpmEntry struct {
	tag, typ uint32
	count    int
	data     []byte
}

// rpmHeader builds an rpm header: a region tag, an index sorted by tag
// and a data store, each value aligned to its type.
type rpmHeader []rpmEntry

func (h *rpmHeader) add(tag, typ uint32, count int, data []byte) {
	*h = append(*h, rpmEntry{tag, typ, count, data})
}

func (h *rpmHeader) str(tag uint32, s string) { h.add(tag, rpmString, 1, append([]byte(s), 0)) }

func (h *rpmHeader) i18n(tag uint32, s string) { h.add(tag, rpmI18NString, 1, append([]byte(s), 0)) }

func (h *rpmHeader) strs(tag uint32, ss []string) {
	var b []byte
	for _, s := range ss {
		b = append(append(b, s...), 0)
	}
	h.add(tag, rpmStringArray, len(ss), b)
}

func (h *rpmHeader) int32s(tag uint32, ns ...uint32) {
	var b []byte
	for _, n := range ns {
		b = binary.BigEndian.AppendUint32(b, n)
	}
	h.add(tag, rpmInt32, len(ns), b)
}

func (h *rpmHeader) int16s(tag uint32, ns ...uint16) {
	var b []byte
	for _, n := range ns {
		b = binary.BigEndian.AppendUint16(b, n)
	}
	h.add(tag, rpmInt16, len(ns), b)
}

// bytes encodes the header with its region: region is 62 for the
// signature header, 63 for the main header.
func (h rpmHeader) bytes(region uint32) []byte {
	entries := slices.SortedFunc(slices.Values(h), func(a, b rpmEntry) int { return cmp.Compare(a.tag, b.tag) })
	n := len(entries) + 1
	var store, index []byte
	entry := func(tag, typ uint32, off int32, count int) []byte {
		var e []byte
		e = binary.BigEndian.AppendUint32(e, tag)
		e = binary.BigEndian.AppendUint32(e, typ)
		e = binary.BigEndian.AppendUint32(e, uint32(off))
		return binary.BigEndian.AppendUint32(e, uint32(count))
	}
	for _, e := range entries {
		align := map[uint32]int{rpmInt16: 2, rpmInt32: 4}[e.typ]
		for align > 0 && len(store)%align != 0 {
			store = append(store, 0)
		}
		index = append(index, entry(e.tag, e.typ, int32(len(store)), e.count)...)
		store = append(store, e.data...)
	}
	trailer := len(store)
	store = append(store, entry(region, rpmBin, int32(-16*n), 16)...)
	out := []byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0}
	out = binary.BigEndian.AppendUint32(out, uint32(n))
	out = binary.BigEndian.AppendUint32(out, uint32(len(store)))
	out = append(out, entry(region, rpmBin, int32(trailer), 16)...)
	out = append(out, index...)
	return append(out, store...)
}

// RPM writes the rpm package of a binary: lead, signature header with
// sizes and digests (no GPG signature), main header, and a gzip cpio
// payload.
func RPM(w io.Writer, m Meta, bin []byte) error {
	version, err := Version("rpm", m.Version)
	if err != nil {
		return err
	}
	arch, ok := Arch("rpm", m.Target)
	if !ok {
		return fmt.Errorf("rpm: no package for %s", m.Target)
	}
	files := Contents(m, "rpm", bin)
	slices.SortFunc(files, func(a, b release.File) int { return cmp.Compare(a.Name, b.Name) })

	var cpio bytes.Buffer
	if err := writeCpio(&cpio, files, m.Mtime); err != nil {
		return err
	}
	var payload bytes.Buffer
	zw, err := gzip.NewWriterLevel(&payload, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := zw.Write(cpio.Bytes()); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}

	name := m.Package()
	var h rpmHeader
	h.strs(100, []string{"C"}) // HEADERI18NTABLE
	h.str(1000, name)
	h.str(1001, version)
	h.str(1002, "1")
	h.i18n(1004, oneLine(m.Description))
	h.i18n(1005, oneLine(m.Description))
	h.int32s(1006, uint32(m.Mtime.Unix()))
	h.str(1007, "tenon")
	if m.License != "" {
		h.str(1014, m.License)
	} else {
		h.str(1014, "Unknown")
	}
	h.i18n(1016, "Unspecified")
	if m.Homepage != "" {
		h.str(1020, m.Homepage)
	}
	h.str(1021, "linux")
	h.str(1022, arch)
	h.str(1015, oneLine(m.Maintainer)) // PACKAGER
	scripts := Scripts(m, "rpm")
	for _, s := range []struct {
		tag, prog uint32
		name      string
	}{{1023, 1085, "prein"}, {1024, 1086, "postin"}, {1025, 1087, "preun"}} {
		h.str(s.tag, string(scripts[s.name]))
		h.str(s.prog, "/bin/sh")
	}
	h.str(1044, name+"-"+version+"-1.src.rpm") // SOURCERPM: marks a binary package

	var (
		sizes, mtimes, flags, devices, inodes, dirIndexes []uint32
		modes, rdevs                                      []uint16
		digests, links, users, groups, langs, bases, dirs []string
		total                                             uint32
	)
	for i, f := range files {
		full := "/" + f.Name
		dir := path.Dir(full) + "/"
		di := slices.Index(dirs, dir)
		if di < 0 {
			di = len(dirs)
			dirs = append(dirs, dir)
		}
		dirIndexes = append(dirIndexes, uint32(di))
		bases = append(bases, path.Base(full))
		sizes = append(sizes, uint32(len(f.Data)))
		total += uint32(len(f.Data))
		modes = append(modes, uint16(fileMode(f)))
		rdevs = append(rdevs, 0)
		mtimes = append(mtimes, uint32(m.Mtime.Unix()))
		var digest string
		if !f.Mode.IsDir() {
			sum := sha256.Sum256(f.Data)
			digest = hex.EncodeToString(sum[:])
		}
		digests = append(digests, digest)
		links = append(links, "")
		var fl uint32
		if f.Name == envPath(m) {
			fl = 1 | 16 // RPMFILE_CONFIG | RPMFILE_NOREPLACE
		}
		flags = append(flags, fl)
		users = append(users, "root")
		groups = append(groups, "root")
		devices = append(devices, 1)
		inodes = append(inodes, uint32(i+1))
		langs = append(langs, "")
	}
	h.int32s(1009, total)
	h.int32s(1028, sizes...)
	h.int16s(1030, modes...)
	h.int16s(1033, rdevs...)
	h.int32s(1034, mtimes...)
	h.strs(1035, digests)
	h.strs(1036, links)
	h.int32s(1037, flags...)
	h.strs(1039, users)
	h.strs(1040, groups)
	h.strs(1047, []string{name})
	h.int32s(1112, 8) // RPMSENSE_EQUAL
	h.strs(1113, []string{version + "-1"})
	const rpmlib = 2 | 8 | 1<<24 // RPMSENSE_LESS | RPMSENSE_EQUAL | RPMSENSE_RPMLIB
	reqs := []string{"rpmlib(CompressedFileNames)", "rpmlib(FileDigests)", "rpmlib(PayloadFilesHavePrefix)"}
	reqVersions := []string{"3.0.4-1", "4.6.0-1", "4.0-1"}
	if strings.Contains(version, "~") {
		reqs, reqVersions = append(reqs, "rpmlib(TildeInVersions)"), append(reqVersions, "4.10.0-1")
	}
	h.strs(1049, reqs)
	h.int32s(1048, slices.Repeat([]uint32{rpmlib}, len(reqs))...)
	h.strs(1050, reqVersions)
	h.str(1064, "4.16.0") // RPMVERSION of the format written
	h.int32s(1095, devices...)
	h.int32s(1096, inodes...)
	h.strs(1097, langs)
	h.int32s(1116, dirIndexes...)
	h.strs(1117, bases)
	h.strs(1118, dirs)
	h.str(1124, "cpio")
	h.str(1125, "gzip")
	h.str(1126, "9")
	h.int32s(5011, 8) // FILEDIGESTALGO: SHA-256
	h.str(5062, "utf-8")
	ps := sha256.Sum256(payload.Bytes())
	h.strs(5092, []string{hex.EncodeToString(ps[:])})
	h.int32s(5093, 8)
	header := h.bytes(63)

	var sig rpmHeader
	s1 := sha1.Sum(header)
	s256 := sha256.Sum256(header)
	sig.str(269, hex.EncodeToString(s1[:]))
	sig.str(273, hex.EncodeToString(s256[:]))
	sig.int32s(1000, uint32(len(header)+payload.Len()))
	sig.int32s(1007, uint32(cpio.Len()))
	sigBytes := sig.bytes(62)
	sigBytes = append(sigBytes, make([]byte, (8-len(sigBytes)%8)%8)...)

	lead := make([]byte, 96)
	copy(lead, []byte{0xed, 0xab, 0xee, 0xdb, 3, 0, 0, 0})
	archnum := map[string]uint16{"x86_64": 1, "i686": 1, "aarch64": 19, "armv7hl": 12}[arch]
	binary.BigEndian.PutUint16(lead[8:], archnum)
	copy(lead[10:75], name+"-"+version+"-1")
	binary.BigEndian.PutUint16(lead[76:], 1) // osnum: linux
	binary.BigEndian.PutUint16(lead[78:], 5) // signature type: header

	for _, b := range [][]byte{lead, sigBytes, header, payload.Bytes()} {
		if _, err := w.Write(b); err != nil {
			return err
		}
	}
	return nil
}
