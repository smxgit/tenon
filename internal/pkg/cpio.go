package pkg

import (
	"fmt"
	"io"
	"time"

	"github.com/smxgit/tenon/internal/release"
)

// fileMode is a mode with its file type bits, as rpm and cpio store it.
func fileMode(f release.File) uint32 {
	if f.Mode.IsDir() {
		return 0o40000 | uint32(f.Mode.Perm())
	}
	return 0o100000 | uint32(f.Mode.Perm())
}

// writeCpio writes files as a newc ("070701") archive, names prefixed
// with "./", inodes numbered from 1 in order.
func writeCpio(w io.Writer, files []release.File, mtime time.Time) error {
	entry := func(ino int, mode uint32, nlink int, size int, name string) error {
		h := fmt.Sprintf("070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X",
			ino, mode, 0, 0, nlink, uint32(mtime.Unix()), size, 0, 0, 0, 0, len(name)+1, 0)
		pad := (4 - (len(h)+len(name)+1)%4) % 4
		_, err := io.WriteString(w, h+name+"\x00"+string(make([]byte, pad)))
		return err
	}
	for i, f := range files {
		nlink := 1
		if f.Mode.IsDir() {
			nlink = 2
		}
		if err := entry(i+1, fileMode(f), nlink, len(f.Data), "./"+f.Name); err != nil {
			return err
		}
		if _, err := w.Write(f.Data); err != nil {
			return err
		}
		if _, err := w.Write(make([]byte, (4-len(f.Data)%4)%4)); err != nil {
			return err
		}
	}
	return entry(0, 0, 1, 0, "TRAILER!!!")
}
