package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon/internal/sign"
)

func TestKeysGenerate(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("dist/"), 0o644)
	var out strings.Builder
	if err := run(context.Background(), []string{"keys", "generate", "--dir", dir}, &out, &out); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	fi, err := os.Stat(filepath.Join(dir, "tenon.key"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("tenon.key: %v %v", err, fi)
	}
	kb, _ := os.ReadFile(filepath.Join(dir, "tenon.key"))
	k, err := sign.ParsePrivate(kb)
	if err != nil {
		t.Fatal(err)
	}
	pb, _ := os.ReadFile(filepath.Join(dir, "tenon.pub"))
	ring, err := sign.ParseRing(pb)
	if err != nil || len(ring) != 1 || ring[0].ID != k.ID {
		t.Fatalf("ring %v %+v", err, ring)
	}
	if gi, _ := os.ReadFile(filepath.Join(dir, ".gitignore")); string(gi) != "dist/\ntenon.key\n" {
		t.Errorf(".gitignore %q", gi)
	}
	for _, want := range []string{k.ID, "RELEASE_SIGNING_KEY", "public-key: tenon.pub"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %s:\n%s", want, out.String())
		}
	}
	if err := run(context.Background(), []string{"keys", "generate", "--dir", dir}, &out, &out); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Errorf("second generate: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "tenon.key")); string(b) != string(kb) {
		t.Error("tenon.key overwritten")
	}
	// No .gitignore: one is created; one that lists the key is kept.
	dir2 := t.TempDir()
	run(context.Background(), []string{"keys", "generate", "--dir", dir2}, &out, &out)
	if gi, _ := os.ReadFile(filepath.Join(dir2, ".gitignore")); string(gi) != "tenon.key\n" {
		t.Errorf("new .gitignore %q", gi)
	}
}

func TestKeysRotate(t *testing.T) {
	dir := t.TempDir()
	var out strings.Builder
	if err := run(context.Background(), []string{"keys", "generate", "--dir", dir}, &out, &out); err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"keys", "rotate", "--dir", dir}, &out, &out); err == nil || !strings.Contains(err.Error(), "move it away") {
		t.Fatalf("rotate with tenon.key: %v", err)
	}
	os.Rename(filepath.Join(dir, "tenon.key"), filepath.Join(dir, "old.key"))
	if err := run(context.Background(), []string{"keys", "rotate", "--dir", dir}, &out, &out); err != nil {
		t.Fatal(err)
	}
	pb, _ := os.ReadFile(filepath.Join(dir, "tenon.pub"))
	ring, err := sign.ParseRing(pb)
	if err != nil || len(ring) != 2 || ring[0].Retired.IsZero() || !ring[1].Retired.IsZero() {
		t.Fatalf("ring %v %+v", err, ring)
	}
	kb, _ := os.ReadFile(filepath.Join(dir, "tenon.key"))
	if k, err := sign.ParsePrivate(kb); err != nil || k.ID != ring[1].ID {
		t.Errorf("new key %v", err)
	}
	if err := run(context.Background(), []string{"keys", "rotate", "--dir", t.TempDir()}, &out, &out); err == nil || !strings.Contains(err.Error(), "tenon.pub") {
		t.Errorf("rotate without a ring: %v", err)
	}
}
