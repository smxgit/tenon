package pkg

import (
	"fmt"
	"io"
	"time"
)

// member is a file of an ar archive.
type member struct {
	name string
	data []byte
}

// writeAr writes an ar archive as dpkg reads it: common format, members
// owned by root, mode 100644, at mtime.
func writeAr(w io.Writer, mtime time.Time, members ...member) error {
	if _, err := io.WriteString(w, "!<arch>\n"); err != nil {
		return err
	}
	for _, m := range members {
		if len(m.name) > 16 {
			return fmt.Errorf("ar: name %q is longer than 16 bytes", m.name)
		}
		h := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8s%-10d`\n", m.name, mtime.Unix(), 0, 0, "100644", len(m.data))
		if _, err := io.WriteString(w, h); err != nil {
			return err
		}
		if _, err := w.Write(m.data); err != nil {
			return err
		}
		if len(m.data)%2 == 1 {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
	}
	return nil
}
