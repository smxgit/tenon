package pkg

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"strconv"
	"strings"
	"testing"
)

// decoded is a decoded header entry: strings, or numbers.
type decoded struct {
	strs []string
	nums []int64
	bin  []byte
}

// readHeader decodes an rpm header at b and returns its entries, its
// length, and whether its region trailer is right.
func readHeader(t *testing.T, b []byte, region uint32) (map[uint32]decoded, int) {
	t.Helper()
	if !bytes.HasPrefix(b, []byte{0x8e, 0xad, 0xe8, 0x01}) {
		t.Fatalf("no header magic: % x", b[:8])
	}
	n := int(binary.BigEndian.Uint32(b[8:]))
	size := int(binary.BigEndian.Uint32(b[12:]))
	index, store := b[16:16+16*n], b[16+16*n:16+16*n+size]
	out := map[uint32]decoded{}
	var prev uint32
	for i := range n {
		e := index[16*i:]
		tag, typ := binary.BigEndian.Uint32(e), binary.BigEndian.Uint32(e[4:])
		off, count := int(int32(binary.BigEndian.Uint32(e[8:]))), int(binary.BigEndian.Uint32(e[12:]))
		if i == 0 {
			if tag != region || typ != 7 || count != 16 || off != size-16 {
				t.Fatalf("region entry %d %d %d %d", tag, typ, off, count)
			}
			tr := store[off:]
			if binary.BigEndian.Uint32(tr) != region || int32(binary.BigEndian.Uint32(tr[8:])) != int32(-16*n) {
				t.Fatalf("region trailer % x", tr[:16])
			}
			prev = tag
			continue
		}
		if tag <= prev {
			t.Fatalf("tags not sorted: %d after %d", tag, prev)
		}
		prev = tag
		var r decoded
		switch typ {
		case 3:
			if off%2 != 0 {
				t.Fatalf("tag %d: int16 at %d", tag, off)
			}
			for j := range count {
				r.nums = append(r.nums, int64(binary.BigEndian.Uint16(store[off+2*j:])))
			}
		case 4:
			if off%4 != 0 {
				t.Fatalf("tag %d: int32 at %d", tag, off)
			}
			for j := range count {
				r.nums = append(r.nums, int64(binary.BigEndian.Uint32(store[off+4*j:])))
			}
		case 6, 8, 9:
			s := store[off:]
			for range count {
				i := bytes.IndexByte(s, 0)
				r.strs = append(r.strs, string(s[:i]))
				s = s[i+1:]
			}
		case 7:
			r.bin = store[off : off+count]
		default:
			t.Fatalf("tag %d: type %d", tag, typ)
		}
		out[tag] = r
	}
	return out, 16 + 16*n + size
}

func TestRPM(t *testing.T) {
	var a, b bytes.Buffer
	if err := RPM(&a, meta(), []byte("binary")); err != nil {
		t.Fatal(err)
	}
	if err := RPM(&b, meta(), []byte("binary")); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatalf("two writes differ (%v)", err)
	}
	p := a.Bytes()
	if !bytes.HasPrefix(p, []byte{0xed, 0xab, 0xee, 0xdb, 3, 0}) || !bytes.HasPrefix(p[10:], []byte("shop-1.2.0-1\x00")) {
		t.Fatalf("lead % x", p[:16])
	}
	sig, n := readHeader(t, p[96:], 62)
	n += (8 - n%8) % 8
	mainStart := 96 + n
	main, m := readHeader(t, p[mainStart:], 63)
	header, payload := p[mainStart:mainStart+m], p[mainStart+m:]
	hs := sha256.Sum256(header)
	if sig[273].strs[0] != hex.EncodeToString(hs[:]) {
		t.Error("RPMSIGTAG_SHA256 does not match the header")
	}
	if sig[1000].nums[0] != int64(len(header)+len(payload)) {
		t.Errorf("RPMSIGTAG_SIZE %d, want %d", sig[1000].nums[0], len(header)+len(payload))
	}
	ps := sha256.Sum256(payload)
	if main[5092].strs[0] != hex.EncodeToString(ps[:]) || main[5093].nums[0] != 8 || main[5011].nums[0] != 8 {
		t.Error("payload digest")
	}
	for tag, want := range map[uint32]string{1000: "shop", 1001: "1.2.0", 1002: "1", 1022: "x86_64", 1021: "linux",
		1124: "cpio", 1125: "gzip", 1044: "shop-1.2.0-1.src.rpm", 1014: "Apache-2.0", 1020: "https://acme.example"} {
		if main[tag].strs == nil || main[tag].strs[0] != want {
			t.Errorf("tag %d = %q, want %q", tag, main[tag].strs, want)
		}
	}
	if main[1006].nums[0] != 1765000000 {
		t.Errorf("BUILDTIME %d", main[1006].nums[0])
	}
	if !strings.Contains(main[1023].strs[0], "useradd") || main[1085].strs[0] != "/bin/sh" {
		t.Error("prein")
	}
	files := map[string]int{}
	for i, base := range main[1117].strs {
		files[main[1118].strs[main[1116].nums[i]]+base] = i
	}
	bin, ok := files["/usr/bin/shop"]
	if !ok {
		t.Fatalf("files %v", files)
	}
	bs := sha256.Sum256([]byte("binary"))
	if main[1030].nums[bin] != 0o100755 || main[1035].strs[bin] != hex.EncodeToString(bs[:]) || main[1028].nums[bin] != 6 {
		t.Errorf("binary: mode %o digest %s", main[1030].nums[bin], main[1035].strs[bin])
	}
	if env := files["/etc/shop/shop.env"]; main[1037].nums[env] != 17 || main[1030].nums[env] != 0o100640 {
		t.Errorf("env file flags %d mode %o", main[1037].nums[env], main[1030].nums[env])
	}
	if d, ok := files["/var/lib/shop"]; !ok || main[1030].nums[d] != 0o40750 {
		t.Errorf("/var/lib/shop missing or mode")
	}
	if _, ok := files["/usr/bin"]; ok {
		t.Error("the package owns /usr/bin")
	}
	zr, err := gzip.NewReader(bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	cpio, _ := io.ReadAll(zr)
	got := readCpio(t, cpio)
	if got["./usr/bin/shop"] != "binary" || len(got) != len(files) {
		t.Errorf("cpio %v, files %v", got, files)
	}
	if main[1007].strs[0] == "" || main[1009].nums[0] == 0 {
		t.Error("build host or size")
	}
}

// readCpio reads a newc archive into names and contents.
func readCpio(t *testing.T, b []byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for {
		if string(b[:6]) != "070701" {
			t.Fatalf("cpio magic %q", b[:6])
		}
		field := func(i int) int {
			v, _ := strconv.ParseUint(string(b[6+8*i:14+8*i]), 16, 32)
			return int(v)
		}
		size, nameSize := field(6), field(11)
		name := string(b[110 : 110+nameSize-1])
		if name == "TRAILER!!!" {
			return out
		}
		off := (110 + nameSize + 3) &^ 3
		out[name] = string(b[off : off+size])
		b = b[(off+size+3)&^3:]
	}
}

func TestRPMTildeVersion(t *testing.T) {
	m := meta()
	m.Version = "v1.2.0-rc.1"
	var b bytes.Buffer
	if err := RPM(&b, m, []byte("binary")); err != nil {
		t.Fatal(err)
	}
	p := b.Bytes()
	_, n := readHeader(t, p[96:], 62)
	n += (8 - n%8) % 8
	main, _ := readHeader(t, p[96+n:], 63)
	if !strings.Contains(strings.Join(main[1049].strs, ","), "rpmlib(TildeInVersions)") {
		t.Errorf("requires %q", main[1049].strs)
	}
}
