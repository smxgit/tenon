package web

import (
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// Upload is a file received in a multipart/form-data request, read by a
// generated Bind method from a field tagged file:"name". Its zero value
// means that no file was sent.
type Upload struct {
	// Name is the client's file name, cleaned: a base name without
	// control characters, at most 255 bytes. It is for display only: never
	// use it as a path.
	Name string
	// Size is the size of the content in bytes.
	Size int64
	// Type is the media type detected from the content, without
	// parameters, such as image/png.
	Type string

	open func() (io.ReadSeekCloser, error)
}

// NewUpload returns the Upload of a file named name (cleaned here) of size
// bytes and type typ, whose content open returns. Generated code builds
// Uploads through the bind package; tests may call it directly.
func NewUpload(name string, size int64, typ string, open func() (io.ReadSeekCloser, error)) Upload {
	return Upload{Name: CleanName(name), Size: size, Type: typ, open: open}
}

// IsZero reports whether no file was sent.
func (u Upload) IsZero() bool { return u.open == nil }

// Open returns the content of the file. The caller closes it.
func (u Upload) Open() (io.ReadSeekCloser, error) {
	if u.open == nil {
		return nil, errors.New("web: no file was uploaded")
	}
	return u.open()
}

// CleanName reduces a client's file name to something safe to show: the
// part after the last slash or backslash, without control or bidi
// characters, at most 255 bytes, never empty ("file"). Upload.Name is
// cleaned with it.
func CleanName(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError || isBidi(r) {
			continue
		}
		if b.Len()+utf8.RuneLen(r) > 255 {
			break
		}
		b.WriteRune(r)
	}
	s := strings.TrimSpace(b.String())
	if s == "" || s == "." || s == ".." {
		return "file"
	}
	return s
}

// isBidi reports the characters that reorder text, which can disguise a
// name such as "invoice\u202egnp.exe".
func isBidi(r rune) bool {
	return r == 0x200e || r == 0x200f || (r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069) || r == 0x061c
}
