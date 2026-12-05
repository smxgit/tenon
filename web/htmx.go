package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"

	"github.com/smxgit/tenon/internal/assets/htmx"
)

// HTMXVersion is the version of the embedded htmx library.
const HTMXVersion = htmx.Version

// asset is an embedded file served under a content-hashed path.
type asset struct {
	path   string
	etag   string
	raw    []byte
	gzip   []byte
	ctype  string
	digest string
}

var htmxAsset = sync.OnceValue(func() *asset {
	return newAsset("/_assets/htmx-"+htmx.Version, ".min.js", "text/javascript; charset=utf-8", htmx.Script)
})

// newAsset hashes and precompresses data once.
func newAsset(base, ext, ctype string, data []byte) *asset {
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	_, _ = zw.Write(data)
	_ = zw.Close()
	return &asset{
		path:   base + "." + digest[:12] + ext,
		etag:   `"` + digest[:32] + `"`,
		raw:    data,
		gzip:   buf.Bytes(),
		ctype:  ctype,
		digest: digest,
	}
}

// HTMXPath returns the URL path of the embedded htmx script. The path
// contains a hash of the file, so it is cached for a year and changes with
// every htmx update. Routers that have a Page group serve it.
//
//	<script src="{{ htmxPath }}" defer></script>
func HTMXPath() string { return htmxAsset().path }

// ServeHTTP serves the asset with a one-year immutable cache, and gzip when
// the client accepts it.
func (a *asset) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", a.ctype)
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("ETag", a.etag)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Add("Vary", "Accept-Encoding")
	if match := r.Header.Get("If-None-Match"); match != "" && strings.Contains(match, a.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := a.raw
	if acceptsGzip(r.Header.Get("Accept-Encoding")) {
		h.Set("Content-Encoding", "gzip")
		body = a.gzip
	}
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(body)
}

// acceptsGzip reports whether an Accept-Encoding value allows gzip.
func acceptsGzip(ae string) bool {
	for part := range strings.SplitSeq(ae, ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.TrimSpace(coding) != "gzip" {
			continue
		}
		q := strings.ReplaceAll(strings.TrimSpace(params), " ", "")
		return q != "q=0" && q != "q=0.0" && q != "q=0.00" && q != "q=0.000"
	}
	return false
}

// wantsFragment reports whether a Page request should get the view without
// its layout. htmx 4 sends HX-Request-Type: full for body-level swaps,
// hx-select and boosted links, and history restoration needs the full page
// too.
func wantsFragment(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true" &&
		r.Header.Get("HX-Request-Type") != "full" &&
		r.Header.Get("HX-History-Restore-Request") != "true"
}
