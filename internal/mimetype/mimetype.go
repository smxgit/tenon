// Package mimetype detects the type of an uploaded file from its content.
//
// The content decides the family, with http.DetectContentType and a few
// signatures it lacks. The client's hints, its declared Content-Type and
// then the file name's extension, may only refine a family into one of
// its formats: a CSV file is text, a .docx file is a zip, and no name
// turns text into HTML or an image.
package mimetype

import (
	"bytes"
	"mime"
	"net/http"
	"path"
	"strings"
)

// refinements are the formats of each family that hints may select, by
// extension.
var refinements = map[string]map[string]string{
	"text/plain": {
		".txt":  "text/plain",
		".csv":  "text/csv",
		".tsv":  "text/tab-separated-values",
		".json": "application/json",
		".md":   "text/markdown",
	},
	"application/zip": {
		".zip":  "application/zip",
		".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
		".odt":  "application/vnd.oasis.opendocument.text",
		".ods":  "application/vnd.oasis.opendocument.spreadsheet",
		".odp":  "application/vnd.oasis.opendocument.presentation",
	},
}

// extensions maps the types Tenon stores to the extension of their keys.
var extensions = map[string]string{
	"image/png":                "png",
	"image/jpeg":               "jpg",
	"image/gif":                "gif",
	"image/webp":               "webp",
	"image/bmp":                "bmp",
	"image/x-icon":             "ico",
	"image/heic":               "heic",
	"image/avif":               "avif",
	"application/pdf":          "pdf",
	"application/x-gzip":       "gz",
	"application/wasm":         "wasm",
	"application/ogg":          "ogg",
	"application/octet-stream": "bin",
	"audio/mpeg":               "mp3",
	"audio/wave":               "wav",
	"audio/aiff":               "aiff",
	"audio/basic":              "au",
	"audio/midi":               "mid",
	"video/mp4":                "mp4",
	"video/webm":               "webm",
	"video/avi":                "avi",
	"font/woff":                "woff",
	"font/woff2":               "woff2",
	"font/ttf":                 "ttf",
	"font/otf":                 "otf",
}

func init() {
	for _, fam := range refinements {
		for ext, typ := range fam {
			extensions[typ] = ext[1:]
		}
	}
}

// Detect returns the type, without parameters, of a file whose first bytes
// (at most 512) are head. declared is the client's Content-Type and name
// its file name: hints that refine text and zip content only.
func Detect(head []byte, declared, name string) string {
	fam := family(head)
	formats, ok := refinements[fam]
	if !ok {
		return fam
	}
	if d := strip(declared); d != "" {
		for _, typ := range formats {
			if typ == d {
				return typ
			}
		}
	}
	if typ, ok := formats[strings.ToLower(path.Ext(name))]; ok {
		return typ
	}
	return fam
}

// family is the type the content shows.
func family(head []byte) string {
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		switch string(head[8:12]) {
		case "heic", "heix", "hevc", "heim", "heis", "mif1":
			return "image/heic"
		case "avif", "avis":
			return "image/avif"
		}
	}
	// Text in UTF-16 or UTF-32 hides markup from the sniffing below:
	// stored as binary, it is never shown as text or a page.
	for _, bom := range []string{"\x00\x00\xfe\xff", "\xff\xfe", "\xfe\xff"} {
		if bytes.HasPrefix(head, []byte(bom)) {
			return "application/octet-stream"
		}
	}
	// DetectContentType says text/plain for HTML after a UTF-8 BOM.
	head = bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))
	typ := strip(http.DetectContentType(head))
	if typ == "text/plain" && isSVG(head) {
		return "image/svg+xml"
	}
	return typ
}

// isSVG reports SVG markup at the start of text, which DetectContentType
// does not know and which runs scripts.
func isSVG(head []byte) bool {
	lead := strings.ToLower(string(bytes.TrimLeft(head, "\t\n\x0c\r ")))
	return strings.HasPrefix(lead, "<svg") || strings.HasPrefix(lead, "<!doctype svg")
}

// strip drops the parameters of a media type, lower-cased.
func strip(t string) string {
	if t == "" {
		return ""
	}
	mt, _, err := mime.ParseMediaType(t)
	if err != nil {
		return ""
	}
	return mt
}

// Refused reports whether typ is never accepted, whatever an app allows:
// content a browser would run as a page or a script.
func Refused(typ string) bool {
	switch typ {
	case "text/html", "text/xml", "application/xml", "image/svg+xml":
		return true
	}
	return false
}

// Extension returns the extension, with its dot, of files of type typ,
// or "" for a type Tenon does not store.
func Extension(typ string) string {
	if e, ok := extensions[typ]; ok {
		return "." + e
	}
	return ""
}

// TypeOf returns the type of files stored with extension ext (with its
// dot), the inverse of Extension, or "" for an unknown extension.
func TypeOf(ext string) string {
	for typ, e := range extensions {
		if "."+e == ext {
			return typ
		}
	}
	return ""
}
