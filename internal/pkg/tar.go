package pkg

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/smxgit/tenon/internal/release"
)

const dirMode = fs.ModeDir

// tarOptions say how a package format writes its tars.
type tarOptions struct {
	// prefix starts every name: "./" for deb.
	prefix string
	// parents adds an entry for every parent directory.
	parents bool
	// trailer writes the end-of-archive blocks; apk concatenates its
	// tars without them.
	trailer bool
	// pax gives extra PAX records of a regular file.
	pax func(release.File) map[string]string
}

// writeTarGz writes files sorted by name, owned by root, at mtime, and
// gzipped without a name or a time in the gzip header.
func writeTarGz(w io.Writer, files []release.File, mtime time.Time, o tarOptions) error {
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	if err := writeTar(zw, files, mtime, o); err != nil {
		return err
	}
	return zw.Close()
}

func writeTar(w io.Writer, files []release.File, mtime time.Time, o tarOptions) error {
	files = slices.Clone(files)
	if o.parents {
		seen := map[string]bool{}
		for _, f := range files {
			seen[f.Name] = true
		}
		for _, f := range files {
			for d := path.Dir(f.Name); d != "."; d = path.Dir(d) {
				if !seen[d] {
					seen[d] = true
					files = append(files, release.File{Name: d, Mode: 0o755 | dirMode})
				}
			}
		}
		if o.prefix == "./" {
			files = append(files, release.File{Name: ".", Mode: 0o755 | dirMode})
		}
	}
	name := func(f release.File) string {
		if f.Name == "." {
			return "./"
		}
		n := o.prefix + f.Name
		if f.Mode.IsDir() {
			n += "/"
		}
		return n
	}
	slices.SortFunc(files, func(a, b release.File) int { return strings.Compare(name(a), name(b)) })
	tw := tar.NewWriter(w)
	for _, f := range files {
		h := &tar.Header{
			Name:    name(f),
			Mode:    int64(f.Mode.Perm()),
			Uid:     f.UID,
			Gid:     f.GID,
			Uname:   "root",
			Gname:   "root",
			ModTime: mtime,
			Format:  tar.FormatPAX,
		}
		if f.Mode&fs.ModeSticky != 0 {
			h.Mode |= 0o1000
		}
		if f.Mode.IsDir() {
			h.Typeflag = tar.TypeDir
		} else {
			h.Typeflag = tar.TypeReg
			h.Size = int64(len(f.Data))
			if o.pax != nil {
				h.PAXRecords = o.pax(f)
			}
		}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if _, err := tw.Write(f.Data); err != nil {
			return err
		}
	}
	if o.trailer {
		return tw.Close()
	}
	return tw.Flush()
}
