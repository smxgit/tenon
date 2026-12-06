// Package release writes what tenon release ships: archives, checksums
// and the files of a Dockerfile, byte for byte the same from the same
// commit.
package release

import (
	"archive/tar"
	"archive/zip"
	"cmp"
	"compress/flate"
	"compress/gzip"
	"io"
	"io/fs"
	"slices"
	"strings"
	"time"
)

// File is an entry of an archive or an image layer. Mode carries
// fs.ModeDir and fs.ModeSticky; UID and GID default to root.
type File struct {
	Name     string
	Mode     fs.FileMode
	Data     []byte
	UID, GID int
}

// sorted returns files by name, so that the order of the inputs does not
// change the bytes.
func sorted(files []File) []File {
	out := slices.Clone(files)
	slices.SortFunc(out, func(a, b File) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func entryName(f File) string {
	if f.Mode.IsDir() && !strings.HasSuffix(f.Name, "/") {
		return f.Name + "/"
	}
	return f.Name
}

// WriteTarGz writes files as a gzip-compressed tar: entries sorted, every
// time set to mtime, no user or group names, no name in the gzip header.
func WriteTarGz(w io.Writer, files []File, mtime time.Time) error {
	gz, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	gz.ModTime = mtime
	if err := WriteTar(gz, files, mtime); err != nil {
		return err
	}
	return gz.Close()
}

// WriteTar writes files as an uncompressed tar, as WriteTarGz.
func WriteTar(w io.Writer, files []File, mtime time.Time) error {
	tw := tar.NewWriter(w)
	for _, f := range sorted(files) {
		h := &tar.Header{
			Name:    entryName(f),
			Mode:    int64(f.Mode.Perm()),
			Uid:     f.UID,
			Gid:     f.GID,
			ModTime: mtime,
			Format:  tar.FormatPAX,
		}
		if f.Mode&fs.ModeSticky != 0 {
			h.Mode |= 0o1000
		}
		if f.Mode.IsDir() {
			h.Typeflag = tar.TypeDir
		} else {
			h.Typeflag, h.Size = tar.TypeReg, int64(len(f.Data))
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(f.Data); err != nil {
			return err
		}
	}
	return tw.Close()
}

// WriteZip writes files as a zip archive, entries sorted and dated mtime.
func WriteZip(w io.Writer, files []File, mtime time.Time) error {
	zw := zip.NewWriter(w)
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})
	for _, f := range sorted(files) {
		h := &zip.FileHeader{Name: entryName(f), Method: zip.Deflate, Modified: mtime}
		if f.Mode.IsDir() {
			h.Method = zip.Store
		}
		h.SetMode(f.Mode)
		fw, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		if _, err := fw.Write(f.Data); err != nil {
			return err
		}
	}
	return zw.Close()
}
