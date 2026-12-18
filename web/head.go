package web

import (
	"context"
	"html"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"

	tenonassets "github.com/smxgit/tenon/internal/assets/tenon"
)

var defaultFavicon = sync.OnceValue(func() *asset {
	d := digest(tenonassets.Favicon)
	return newAsset("/_assets/tenon-favicon."+d[:12]+".svg", "image/svg+xml", tenonassets.Favicon, d)
})

// Asset returns the fingerprinted URL of a static file served by
// [Router.Static], such as Asset(ctx, "logo.png"). Use it in templates: templ
// components and typed handlers have ctx.
func Asset(ctx context.Context, name string) string {
	name = strings.TrimPrefix(name, "/")
	if st := stateFrom(ctx); st != nil && st.router != nil {
		if p, ok := st.router.assetPath(name); ok {
			return p
		}
	}
	return "/" + name
}

func (r *Router) assetPath(name string) (string, bool) {
	r.mu.Lock()
	sets := r.assets
	r.mu.Unlock()
	for _, a := range sets {
		if ast, ok := a.byName[name]; ok {
			return ast.path, true
		}
	}
	return "", false
}

// Head renders what a page needs in its <head>: the htmx script and the
// extensions modules asked for (see [Router.HTMXExtension]), a
// stylesheet link for each .css file at the root of the static files, and
// the favicon. In templ: @web.Head(); in html/template, through
// [TemplateLayout].
func Head() View {
	return ViewFunc(func(ctx context.Context, w io.Writer) error {
		var b strings.Builder
		b.WriteString(`<script src="` + HTMXPath() + `" defer></script>` + "\n")
		st := stateFrom(ctx)
		if st != nil && st.router != nil {
			for _, p := range st.router.extensionPaths() {
				b.WriteString(`<script src="` + html.EscapeString(p) + `" defer></script>` + "\n")
			}
			for _, css := range st.router.stylesheets() {
				b.WriteString(`<link rel="stylesheet" href="` + html.EscapeString(css) + `">` + "\n")
			}
			fav, ctype := st.router.faviconLink()
			b.WriteString(`<link rel="icon" href="` + html.EscapeString(fav) + `" type="` + ctype + `">` + "\n")
		}
		_, err := io.WriteString(w, b.String())
		return err
	})
}

// stylesheets lists the fingerprinted .css files at the root of every
// static set, sorted by name.
func (r *Router) stylesheets() []string {
	r.mu.Lock()
	sets := r.assets
	r.mu.Unlock()
	var names []string
	byName := map[string]string{}
	for _, a := range sets {
		for name, ast := range a.byName {
			if path.Ext(name) == ".css" && !strings.Contains(name, "/") {
				names = append(names, name)
				byName[name] = ast.path
			}
		}
	}
	slices.Sort(names)
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = byName[n]
	}
	return out
}

// faviconLink returns the favicon URL and type: the configured file, else
// favicon.svg, .ico or .png among the static files, else Tenon's.
func (r *Router) faviconLink() (string, string) {
	candidates := []string{"favicon.svg", "favicon.ico", "favicon.png"}
	if r.favicon != "" {
		candidates = []string{strings.TrimPrefix(r.favicon, "/")}
	}
	for _, name := range candidates {
		if p, ok := r.assetPath(name); ok {
			return p, contentType(name, nil)
		}
	}
	return defaultFavicon().path, "image/svg+xml"
}

// serveFavicon answers /favicon.ico, which browsers request on their own:
// the application's favicon.ico if it has one, else 204 (the page links
// its icon through Head).
func (r *Router) serveFavicon(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	sets := r.assets
	r.mu.Unlock()
	for _, a := range sets {
		if ast, ok := a.byName["favicon.ico"]; ok {
			ast.serve(w, req, "public, max-age=86400")
			return
		}
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.WriteHeader(http.StatusNoContent)
}
