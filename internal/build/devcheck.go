package build

import (
	"bytes"
	"fmt"
	"io"
	"os"
)

// marker is devmode.Marker, spelled in two parts so that this package,
// linked into tenon itself, does not hold it.
const marker = "tenon-devmode-" + "3f9c2b7e"

// chunk is how much of the binary CheckNoDevmode reads at a time.
const chunk = 1 << 20

// CheckNoDevmode fails when the binary at bin holds dev mode code: it was
// built with the tenondev tag, which only tenon dev uses.
func CheckNoDevmode(bin string) error {
	f, err := os.Open(bin)
	if err != nil {
		return err
	}
	defer f.Close()
	m := []byte(marker)
	buf := make([]byte, chunk+len(m)-1)
	keep := 0 // bytes carried over from the previous chunk
	for {
		n, err := io.ReadFull(f, buf[keep:])
		total := keep + n
		if bytes.Contains(buf[:total], m) {
			return fmt.Errorf("%s: built with the tenondev tag (dev mode code inside): rebuild without it", bin)
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return nil
		}
		if err != nil {
			return err
		}
		keep = len(m) - 1
		copy(buf, buf[total-keep:total])
	}
}
