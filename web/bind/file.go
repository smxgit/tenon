package bind

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"slices"
	"strings"

	"github.com/smxgit/tenon/internal/mimetype"
	"github.com/smxgit/tenon/web"
)

// maxMemory is how much of a multipart body is kept in memory; bigger
// parts go to temporary files, which net/http removes after the request.
const maxMemory = 1 << 20

// ParseBody parses the form of r: its query and, for a POST, PUT or
// PATCH, its urlencoded or multipart body. Generated Bind methods call it
// before reading any form or file field. With files, a body that is not
// multipart/form-data is a 400. A body over the route's limit returns the
// *http.MaxBytesError, which the router answers with a 413.
func ParseBody(r *http.Request, files bool) error {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var err error
	switch {
	case mt == "multipart/form-data":
		err = r.ParseMultipartForm(maxMemory)
	case files && HasBody(r):
		return web.BadRequest("expected multipart/form-data")
	default:
		err = r.ParseForm()
	}
	if err == nil {
		return nil
	}
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return err
	}
	return web.BadRequest("invalid form").WithCause(err)
}

// File reads the file field name of r, parsed by ParseBody, into dst: no
// file leaves dst zero. It records a problem for field when more than one
// file was sent, the file is over maxSize bytes, or its detected type is
// refused or not in types.
func File(e *Errors, field string, dst *web.Upload, r *http.Request, name string, maxSize int64, types []string) {
	fhs := fileHeaders(r, name)
	switch len(fhs) {
	case 0:
		return
	case 1:
	default:
		e.Add(field, "expected one file")
		return
	}
	if u, ok := upload(e, field, fhs[0], maxSize, types); ok {
		*dst = u
	}
}

// Files reads the files of field name of r into dst, as [File] does for
// each, and records a problem when there are more than max.
func Files(e *Errors, field string, dst *[]web.Upload, r *http.Request, name string, maxSize int64, max int, types []string) {
	fhs := fileHeaders(r, name)
	if len(fhs) > max {
		e.Add(field, fmt.Sprintf("at most %d files", max))
		return
	}
	us := make([]web.Upload, 0, len(fhs))
	for _, fh := range fhs {
		u, ok := upload(e, field, fh, maxSize, types)
		if !ok {
			return
		}
		us = append(us, u)
	}
	*dst = us
}

// RequiredFile records a problem when no file was sent.
func RequiredFile(e *Errors, field string, u web.Upload) {
	if u.IsZero() {
		e.Add(field, "is required")
	}
}

func fileHeaders(r *http.Request, name string) []*multipart.FileHeader {
	if r.MultipartForm == nil {
		return nil
	}
	return r.MultipartForm.File[name]
}

// upload checks one received file and returns its Upload.
func upload(e *Errors, field string, fh *multipart.FileHeader, maxSize int64, types []string) (web.Upload, bool) {
	if fh.Size > maxSize {
		e.Add(field, "must be at most "+sizeText(maxSize))
		return web.Upload{}, false
	}
	f, err := fh.Open()
	if err != nil {
		e.Add(field, "could not be read")
		return web.Upload{}, false
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	f.Close()
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		e.Add(field, "could not be read")
		return web.Upload{}, false
	}
	typ := mimetype.Detect(head[:n], fh.Header.Get("Content-Type"), fh.Filename)
	if mimetype.Refused(typ) {
		e.Add(field, "this type of file is not accepted")
		return web.Upload{}, false
	}
	if !slices.Contains(types, typ) {
		e.Add(field, "must be one of: "+strings.Join(types, ", "))
		return web.Upload{}, false
	}
	open := func() (io.ReadSeekCloser, error) { return fh.Open() }
	return web.NewUpload(fh.Filename, fh.Size, typ, open), true
}

// sizeText writes n bytes with the largest unit that divides it evenly.
func sizeText(n int64) string {
	for _, u := range []struct {
		size int64
		name string
	}{{1 << 30, "GB"}, {1 << 20, "MB"}, {1 << 10, "KB"}} {
		if n >= u.size && n%u.size == 0 {
			return fmt.Sprintf("%d %s", n/u.size, u.name)
		}
	}
	return fmt.Sprintf("%d B", n)
}
