package web

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestCleanName(t *testing.T) {
	for in, want := range map[string]string{
		`C:\fakepath\a.png`:  "a.png",
		"../../x":            "x",
		"a\x00b.png":         "ab.png",
		"\u202egnp.exe":      "gnp.exe",
		"":                   "file",
		"..":                 "file",
		" report final.pdf ": "report final.pdf",
	} {
		if got := CleanName(in); got != want {
			t.Errorf("CleanName(%q) = %q, want %q", in, got, want)
		}
	}
	long := CleanName(strings.Repeat("é", 300))
	if len(long) > 255 || !utf8.ValidString(long) {
		t.Errorf("long name: %d bytes, valid %v", len(long), utf8.ValidString(long))
	}
}

func TestUploadZero(t *testing.T) {
	var u Upload
	if !u.IsZero() {
		t.Error("zero Upload is not zero")
	}
	if _, err := u.Open(); err == nil {
		t.Error("Open of no file succeeded")
	}
}

func FuzzCleanName(f *testing.F) {
	f.Add(`C:\fakepath\a.png`)
	f.Add("\u202e../x\x7f")
	f.Fuzz(func(t *testing.T, in string) {
		got := CleanName(in)
		if got == "" || len(got) > 255 || !utf8.ValidString(got) || strings.ContainsAny(got, `/\`) {
			t.Fatalf("CleanName(%q) = %q", in, got)
		}
		for _, r := range got {
			if r < 0x20 || r == 0x7f {
				t.Fatalf("CleanName(%q) = %q: control character", in, got)
			}
		}
	})
}
