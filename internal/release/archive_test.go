package release

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"slices"
	"testing"
	"time"
)

var epoch = time.Unix(1_700_000_000, 0).UTC()

func sample() []File {
	return []File{
		{Name: "b/run", Mode: 0o755, Data: []byte("#!/bin/sh\n")},
		{Name: "a.txt", Mode: 0o644, Data: []byte("hello")},
		{Name: "b", Mode: fs.ModeDir | 0o755},
		{Name: "tmp", Mode: fs.ModeDir | fs.ModeSticky | 0o777},
		{Name: "data", Mode: fs.ModeDir | 0o755, UID: 65532, GID: 65532},
	}
}

func TestWriteTarGz(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteTarGz(&buf, sample(), epoch); err != nil {
		t.Fatal(err)
	}
	gz, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	if gz.Name != "" || !gz.ModTime.Equal(epoch) {
		t.Errorf("gzip header: %q %v", gz.Name, gz.ModTime)
	}
	tr := tar.NewReader(gz)
	var names []string
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
		if !h.ModTime.Equal(epoch) || h.Uname != "" || h.Gname != "" {
			t.Errorf("%s: %v %q %q", h.Name, h.ModTime, h.Uname, h.Gname)
		}
		switch h.Name {
		case "b/run":
			if h.Mode != 0o755 || h.Uid != 0 {
				t.Errorf("b/run mode %o uid %d", h.Mode, h.Uid)
			}
		case "tmp/":
			if h.Typeflag != tar.TypeDir || h.Mode&0o1777 != 0o1777 {
				t.Errorf("tmp mode %o", h.Mode)
			}
		case "data/":
			if h.Uid != 65532 || h.Gid != 65532 {
				t.Errorf("data owner %d:%d", h.Uid, h.Gid)
			}
		}
	}
	if want := []string{"a.txt", "b/", "b/run", "data/", "tmp/"}; !slices.Equal(names, want) {
		t.Errorf("entries %q, want %q", names, want)
	}
	var again bytes.Buffer
	if err := WriteTarGz(&again, sample(), epoch); err != nil || !bytes.Equal(buf.Bytes(), again.Bytes()) {
		t.Errorf("two writes differ (%v)", err)
	}
}

func TestWriteZip(t *testing.T) {
	var buf, again bytes.Buffer
	if err := WriteZip(&buf, sample(), epoch); err != nil {
		t.Fatal(err)
	}
	if err := WriteZip(&again, sample(), epoch); err != nil || !bytes.Equal(buf.Bytes(), again.Bytes()) {
		t.Fatalf("two writes differ (%v)", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		if !f.Modified.Equal(epoch) {
			t.Errorf("%s modified %v", f.Name, f.Modified)
		}
		if f.Name == "b/run" && f.Mode()&0o111 == 0 {
			t.Errorf("b/run not executable: %v", f.Mode())
		}
	}
	if want := []string{"a.txt", "b/", "b/run", "data/", "tmp/"}; !slices.Equal(names, want) {
		t.Errorf("entries %q", names)
	}
}
