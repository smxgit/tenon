// Package cases holds one example of each rule; "want" comments mark
// the lines a rule must report, every other line must stay silent.
package cases

import (
	"context"
	crand "crypto/rand"
	"crypto/tls"
	"database/sql"
	"fmt"
	"html/template"
	mrand "math/rand"
	"math/rand/v2"
	"net/http"
	"reflect"
	"time"

	"github.com/smxgit/tenon/data"
)

func queries(ctx context.Context, db *sql.DB, tx *sql.Tx, tdb *data.DB, name string, n int) {
	db.Query("SELECT * FROM t WHERE name = '" + name + "'")     // want sql-concat
	db.QueryContext(ctx, fmt.Sprintf("SELECT %s FROM t", name)) // want sql-concat
	tx.Exec("DELETE FROM t WHERE name = " + name)               // want sql-concat
	tdb.Query(ctx, "SELECT 1 WHERE x = "+name)                  // want sql-concat
	db.Exec("DELETE FROM t WHERE id = ?", n)
	db.Query(fmt.Sprintf("SELECT %d", 1))
	const base = "SELECT * FROM t"
	db.Query(base+" WHERE id = ?", n)
	tdb.Exec(ctx, "UPDATE t SET n = ?", n)
	ids := []any{1, 2}
	tdb.Query(ctx, "SELECT * FROM t WHERE "+data.InList("id", len(ids), false), ids...)
	tdb.Query(ctx, "SELECT * FROM t WHERE "+data.InList(name, len(ids), false), ids...) // want sql-concat
	scan := func(r data.Row, n *int) error { return r.Scan(n) }
	data.All(ctx, tdb, scan, "SELECT n FROM t WHERE name = '"+name+"'") // want sql-concat
	data.All(ctx, tdb, scan, "SELECT n FROM t WHERE name = ?", name)
}

// exists forwards its query: callers are not checked, so it is reported.
func exists(ctx context.Context, tdb *data.DB, q string) error {
	return tdb.QueryRow(ctx, q).Scan() // want sql-concat
}

var insecure = &tls.Config{InsecureSkipVerify: true} // want tls-insecure
var secure = tls.Config{InsecureSkipVerify: false}

func tlsFrom(skip bool) *tls.Config {
	c := &tls.Config{InsecureSkipVerify: skip} // want tls-insecure
	c.InsecureSkipVerify = true                // want tls-insecure
	c.InsecureSkipVerify = false
	return c
}

func newToken() string {
	return fmt.Sprint(mrand.Int63()) // want weak-rand
}

func ids() {
	sessionID := rand.Int64() // want weak-rand
	_ = sessionID
	v := struct{ CSRF uint32 }{CSRF: rand.Uint32()} // want weak-rand
	_ = v
}

func dice() int { return mrand.Intn(6) }

func goodToken() []byte {
	token := make([]byte, 16)
	crand.Read(token)
	return token
}

func html(s string) {
	_ = template.HTML(s) // want raw-html
	_ = template.JS(s)   // want raw-html
	_ = template.HTML("<b>bold</b>")
	_ = template.URL("https://example.com")
}

func servers(h http.Handler) {
	_ = &http.Server{Addr: ":8080", Handler: h} // want server-timeouts
	http.ListenAndServe(":8080", h)             // want server-timeouts
	_ = &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
}

func byName(v reflect.Value, t reflect.Type, name string, i int) {
	v.MethodByName(name) // want method-by-name
	t.MethodByName(name) // want method-by-name
	v.Method(i)          // want method-by-name
	v.Method(0)
}
