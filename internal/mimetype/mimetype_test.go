package mimetype

import (
	"strings"
	"testing"
	"unicode/utf8"
)

var (
	png  = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	jpeg = []byte("\xff\xd8\xff\xe0\x00\x10JFIF")
	zip  = []byte("PK\x03\x04\x14\x00\x06\x00")
	text = []byte("a,b\n1,2\n")
)

func ftyp(brand string) []byte {
	return []byte("\x00\x00\x00\x18ftyp" + brand + "\x00\x00\x00\x00mif1")
}

func TestDetectFamilies(t *testing.T) {
	for _, c := range []struct {
		head []byte
		want string
	}{
		{png, "image/png"},
		{jpeg, "image/jpeg"},
		{[]byte("%PDF-1.7\n"), "application/pdf"},
		{text, "text/plain"},
		{[]byte("<html><body>x"), "text/html"},
		{[]byte("<?xml version=\"1.0\"?><a/>"), "text/xml"},
		{[]byte("  <svg xmlns=\"http://www.w3.org/2000/svg\"><script/></svg>"), "image/svg+xml"},
		{[]byte("\xef\xbb\xbf<html><script>x</script>"), "text/html"},
		{[]byte("\xfe\xff\x00<\x00h\x00t\x00m\x00l\x00>"), "application/octet-stream"},
		{[]byte("\xff\xfe<\x00h\x00t\x00m\x00l\x00>\x00"), "application/octet-stream"},
		{[]byte("<!DOCTYPE svg PUBLIC \"-//W3C//DTD SVG 1.1//EN\"><svg onload=alert(1)>"), "image/svg+xml"},
		{[]byte("\xef\xbb\xbf<svg onload=alert(1)>"), "image/svg+xml"},
		{[]byte("\xef\xbb\xbfa,b\n1,2\n"), "text/plain"},
		{ftyp("heic"), "image/heic"},
		{ftyp("avif"), "image/avif"},
		{[]byte{0x00, 0x01, 0x02, 0xfe, 0xff, 0x10}, "application/octet-stream"},
	} {
		if got := Detect(c.head, "", ""); got != c.want {
			t.Errorf("Detect(%q) = %q, want %q", c.head, got, c.want)
		}
	}
}

func TestDetectRefines(t *testing.T) {
	const docx = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	for _, c := range []struct {
		head           []byte
		declared, name string
		want           string
	}{
		{text, "", "a.csv", "text/csv"},
		{text, "text/csv", "a.txt", "text/csv"},
		{text, "application/vnd.ms-excel", "a.csv", "text/csv"},
		{text, "text/html", "a.html", "text/plain"},
		{text, "", "a.png", "text/plain"},
		{png, "text/html", "a.html", "image/png"},
		{zip, "", "r.docx", docx},
		{zip, "", "R.DOCX", docx},
		{zip, "", "r.zip", "application/zip"},
		{text, "", "d.json", "application/json"},
		{text, "text/markdown; charset=utf-8", "", "text/markdown"},
	} {
		if got := Detect(c.head, c.declared, c.name); got != c.want {
			t.Errorf("Detect(%q, %q, %q) = %q, want %q", c.head, c.declared, c.name, got, c.want)
		}
	}
}

func TestRefused(t *testing.T) {
	for _, typ := range []string{"text/html", "text/xml", "application/xml", "image/svg+xml"} {
		if !Refused(typ) {
			t.Errorf("Refused(%q) = false", typ)
		}
	}
	for _, typ := range []string{"text/plain", "image/png"} {
		if Refused(typ) {
			t.Errorf("Refused(%q) = true", typ)
		}
	}
}

func TestExtension(t *testing.T) {
	for typ, want := range map[string]string{
		"image/jpeg": ".jpg",
		"text/csv":   ".csv",
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document": ".docx",
		"application/octet-stream": ".bin",
		"nope/x":                   "",
	} {
		if got := Extension(typ); got != want {
			t.Errorf("Extension(%q) = %q, want %q", typ, got, want)
		}
	}
}

func FuzzDetect(f *testing.F) {
	f.Add(png, "text/html", "a.html")
	f.Add(text, "text/csv", "a.csv")
	f.Add(zip, "", "a.docx")
	f.Fuzz(func(t *testing.T, head []byte, declared, name string) {
		if len(head) > 512 {
			head = head[:512]
		}
		got := Detect(head, declared, name)
		if strings.ContainsAny(got, "; ") || !utf8.ValidString(got) {
			t.Fatalf("Detect = %q", got)
		}
		if fam := Detect(head, "", ""); fam != "text/plain" && fam != "application/zip" && got != fam {
			t.Fatalf("refined %q into %q", fam, got)
		}
	})
}

func TestTypeOf(t *testing.T) {
	for typ, ext := range extensions {
		if got := TypeOf("." + ext); got != typ {
			t.Errorf("TypeOf(.%s) = %q, want %q", ext, got, typ)
		}
	}
	if got := TypeOf(".exe"); got != "" {
		t.Errorf("TypeOf(.exe) = %q", got)
	}
}
