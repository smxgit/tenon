package web

import (
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

// Assets serves the files of a file system under a prefix. Each file has
// two URLs: its plain path (/static/app.css), revalidated on every use,
// and a fingerprinted path (/static/app.3f2a9c1b7d0e.css) cached for a year,
// which [Assets.Path] returns for templates.
type Assets struct {
	prefix string
	byName map[string]*asset // "css/app.css"
	byHash map[string]*asset // "css/app.3f2a9c1b7d0e.css"
}

// Static serves every file of fsys under prefix, for GET and HEAD. Like a
// group, it needs an access option: [Public] for ordinary assets. Files are
// read once, at registration: embed them with go:embed so the binary is
// self-contained. Hidden files and directories (".name") are skipped.
// Applications usually leave this to tenon.Embed, which serves static/ under
// /static; templates get the URLs with [Asset] and [Head].
//
//	assets := router.Static("/static", os.DirFS("public"), web.Public())
//	assets.Path("app.css") // "/static/app.3f2a9c1b7d0e.css"
func (r *Router) Static(prefix string, fsys fs.FS, opts ...Option) *Assets {
	prefix = strings.TrimSuffix(prefix, "/")
	if !strings.HasPrefix(prefix, "/") {
		panic(fmt.Sprintf("web: static prefix %q must start with /", prefix))
	}
	a := &Assets{prefix: prefix, byName: map[string]*asset{}, byHash: map[string]*asset{}}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		sum := digest(data)
		hashed := fingerprint(name, sum[:12])
		ast := newAsset(prefix+"/"+hashed, contentType(name, data), data, sum)
		a.byName[name] = ast
		a.byHash[hashed] = ast
		return nil
	})
	if err != nil {
		panic(fmt.Sprintf("web: static %s: %v", prefix, err))
	}
	r.mu.Lock()
	base := r.defaults
	r.mu.Unlock()
	cfg := base.with(opts)
	cfg.onError = r.writeJSONError
	r.register(http.MethodGet, prefix+"/{path...}", cfg, http.HandlerFunc(a.serveHTTP), kindJSON)
	r.addAssets(a)
	return a
}

// Path returns the fingerprinted URL of the file name ("css/app.css"). For
// a name that is not in the file system it returns the plain URL, which
// answers 404.
func (a *Assets) Path(name string) string {
	name = strings.TrimPrefix(name, "/")
	if ast, ok := a.byName[name]; ok {
		return ast.path
	}
	return a.prefix + "/" + name
}

func (a *Assets) serveHTTP(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("path")
	if ast, ok := a.byName[name]; ok {
		// Plain path: may change with the next deployment.
		ast.serve(w, r, "no-cache")
		return
	}
	if ast, ok := a.byHash[name]; ok {
		ast.ServeHTTP(w, r)
		return
	}
	// An outdated fingerprint (a page rendered before a deployment, or a
	// dev reload): send the browser to the current version of the file.
	if plain, ok := unfingerprint(name); ok {
		if ast, ok := a.byName[plain]; ok {
			w.Header().Set("Cache-Control", "no-store")
			http.Redirect(w, r, ast.path, http.StatusTemporaryRedirect)
			return
		}
	}
	http.NotFound(w, r)
}

// addAssets records a for Asset and Head.
func (r *Router) addAssets(a *Assets) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.assets = append(r.assets, a)
}

// fingerprint inserts hash before the extension: css/app.css becomes
// css/app.<hash>.css; a name without extension gets it at the end.
func fingerprint(name, hash string) string {
	dir, file := path.Split(name)
	ext := path.Ext(file)
	if ext == "" || ext == file {
		return dir + file + "." + hash
	}
	return dir + strings.TrimSuffix(file, ext) + "." + hash + ext
}

// unfingerprint reverses fingerprint for any 12-hex-digit hash.
func unfingerprint(name string) (string, bool) {
	dir, file := path.Split(name)
	parts := strings.Split(file, ".")
	for i := len(parts) - 1; i >= 1; i-- {
		if isHash(parts[i]) {
			return dir + strings.Join(append(parts[:i:i], parts[i+1:]...), "."), true
		}
	}
	return "", false
}

func isHash(s string) bool {
	if len(s) != 12 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// contentType uses the extension, then the content. Text types get UTF-8.
func contentType(name string, data []byte) string {
	ct := mime.TypeByExtension(path.Ext(name))
	if ct == "" {
		ct = http.DetectContentType(data)
	}
	if strings.HasPrefix(ct, "text/") && !strings.Contains(ct, "charset") {
		ct += "; charset=utf-8"
	}
	return ct
}
