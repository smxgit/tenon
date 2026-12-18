package files

import (
	"path"
	"regexp"
	"strings"
	"testing"
)

var keyRE = regexp.MustCompile(`^[a-z2-7]{2}/[a-z2-7]{26}\.png$`)

func TestNewKey(t *testing.T) {
	a, err := newKey("image/png")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newKey("image/png")
	if !keyRE.MatchString(a) || a == b {
		t.Fatalf("keys %q, %q", a, b)
	}
	if a[:2] != a[3:5] {
		t.Errorf("shard of %q is not the id's prefix", a)
	}
	if !validKey(a) {
		t.Errorf("validKey(%q) = false", a)
	}
	if _, err := newKey("nope/x"); err == nil {
		t.Error("a key for an unknown type")
	}
}

func TestValidKey(t *testing.T) {
	id := "abcdefghijklmnopqrstuvwxyz"
	good := "ab/" + id + ".png"
	if !validKey(good) {
		t.Fatalf("validKey(%q) = false", good)
	}
	for _, k := range []string{
		"../ab/" + id + ".png", "ab/../" + id + ".png", `ab\` + id + ".png", "/ab/" + id + ".png",
		"AB/" + strings.ToUpper(id) + ".png", "cd/" + id + ".png", "ab/" + id + ".png/x",
		"ab/" + id, "ab/" + id + ".PNG", "ab/" + id + ".abcdef", "ab/" + id[:25] + ".png",
		"ab/" + id[:25] + "1.png", "ab/" + id + ".", "", "ab//" + id + ".png",
	} {
		if validKey(k) {
			t.Errorf("validKey(%q) = true", k)
		}
	}
}

func FuzzValidKey(f *testing.F) {
	f.Add("ab/abcdefghijklmnopqrstuvwxyz.png")
	f.Add("../x")
	f.Fuzz(func(t *testing.T, k string) {
		if !validKey(k) {
			return
		}
		if path.Clean(k) != k || strings.Contains(k, "..") || strings.Contains(k, `\`) || strings.Count(k, "/") != 1 {
			t.Fatalf("validKey(%q) = true", k)
		}
	})
}
