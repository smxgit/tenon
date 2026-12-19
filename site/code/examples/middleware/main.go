// Command middleware is the example of the guide page "Middleware".
package main

import (
	"context"
	"net/http"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/web"
)

func main() {
	tenon.Run(wire)
}

// #region write
// noIndex asks search engines not to index the answers. A middleware is
// a function that takes the next handler and returns a handler.
func noIndex(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex")
		next.ServeHTTP(w, r) // the rest of the chain, then the handler
	})
}

// #endregion write

// #region trace
// trace adds its name to the X-Trace header, to show the order.
func trace(name string) web.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Add("X-Trace", name)
			next.ServeHTTP(w, r)
		})
	}
}

// #endregion trace

// #region wire
func wire(a *tenon.App) error {
	a.Access(web.Public())
	a.Use(trace("app")) // every request

	// Route options: revalidate with an ETag, keep a minute.
	a.GET("/products", products, web.ETag(), web.CacheControl("max-age=60"))

	// A group's middlewares wrap its routes only.
	admin := a.Group("/admin", web.Middleware(noIndex), trace("admin"))
	admin.GET("/stats", stats, trace("route"))
	return nil
}

// #endregion wire

func products(ctx context.Context, _ web.NoInput) ([]string, error) {
	return []string{"tea", "coffee"}, nil
}

func stats(ctx context.Context, _ web.NoInput) (map[string]int, error) {
	return map[string]int{"orders": 12}, nil
}
