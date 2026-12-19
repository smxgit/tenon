package web_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/smxgit/tenon/web"
)

func ExampleETag() {
	r := web.NewRouter(web.RouterOptions{})
	r.Handle("GET", "/stock", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "12 lamps")
	}), web.Public(), web.ETag())

	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", "/stock", nil))
	tag := rec.Header().Get("ETag")
	fmt.Println(rec.Code, rec.Header().Get("Cache-Control"))

	// The browser asks again with the tag it got: nothing changed.
	req := httptest.NewRequest("GET", "/stock", nil)
	req.Header.Set("If-None-Match", tag)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	fmt.Println(rec.Code, rec.Body.Len())
	// Output:
	// 200 no-cache
	// 304 0
}
