package main

import (
	"encoding/json"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/smxgit/tenon/data"
	"github.com/smxgit/tenon/site/code/sitetest"
	"github.com/smxgit/tenon/starters/sqlite"
)

const js = "application/json"

// start runs the shop on a new database file and returns its URL and
// the file's datasource URL.
func start(t *testing.T) (string, string) {
	t.Helper()
	url := "sqlite:" + filepath.Join(t.TempDir(), "shop.db")
	app, err := sitetest.Launch(t, wire, sitetest.Options{Assets: assets, Keys: []string{"datasource.url=" + url}})
	if err != nil {
		t.Fatal(err)
	}
	return app.URL, url
}

func post(t *testing.T, url, body string) sitetest.Result {
	return sitetest.Send(t, "POST", url, js, body)
}

func seed(t *testing.T, base string) {
	for _, p := range []string{
		`{"name":"Green tea","price_cents":450,"stock":10}`,
		`{"name":"Espresso","price_cents":250,"stock":0}`,
		`{"name":"Teapot","price_cents":3500,"stock":2}`,
		`{"name":"Black tea","price_cents":400,"stock":5}`,
	} {
		if r := post(t, base+"/api/products", p); r.Status != 200 {
			t.Fatalf("create = %d %s", r.Status, r.Body)
		}
	}
}

// The migrations ran at start, in order, and are recorded.
func TestMigrations(t *testing.T) {
	_, url := start(t)
	sqlDB, err := sqlite.Open(url)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	sub, _ := fs.Sub(migrations, "migrations")
	states, err := data.New(sqlDB, sqlite.Dialect).MigrationStatus(t.Context(), sub)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range states {
		if !s.Applied {
			t.Errorf("%s not applied", s.File)
		}
		got = append(got, s.File)
	}
	if strings.Join(got, " ") != "0001_products.up.sql 0002_orders.up.sql" {
		t.Errorf("migrations = %v", got)
	}
}

// Insert sets the key, the version and the dates.
func TestInsert(t *testing.T) {
	base, _ := start(t)
	r := post(t, base+"/api/products", `{"name":"Green tea","price_cents":450,"stock":10}`)
	var p map[string]any
	json.Unmarshal([]byte(r.Body), &p)
	if p["ID"] != 1.0 || p["Version"] != 1.0 || p["CreatedAt"] == "0001-01-01T00:00:00Z" || p["CreatedAt"] != p["UpdatedAt"] {
		t.Errorf("inserted = %s", r.Body)
	}
}

// An update with the version read earlier wins once; the second, stale,
// is a 409.
func TestOptimisticLock(t *testing.T) {
	base, _ := start(t)
	seed(t, base)
	first := sitetest.Send(t, "PUT", base+"/api/products/1/price", js, `{"price_cents":500,"version":1}`)
	stale := sitetest.Send(t, "PUT", base+"/api/products/1/price", js, `{"price_cents":300,"version":1}`)
	if first.Status != 200 || !strings.Contains(first.Body, `"Version":2`) || stale.Status != 409 {
		t.Errorf("first = %d %s\nstale = %d %s", first.Status, first.Body, stale.Status, stale.Body)
	}
	if r := sitetest.Send(t, "PUT", base+"/api/products/99/price", js, `{"price_cents":1,"version":1}`); r.Status != 404 {
		t.Errorf("missing = %d", r.Status)
	}
}

// The derived queries and the //tenon:query answer what their names say.
func TestQueries(t *testing.T) {
	base, _ := start(t)
	seed(t, base)
	names := func(path string) string {
		_, body := sitetest.Get(t, base+path)
		var ps []Product
		json.Unmarshal([]byte(body), &ps)
		var n []string
		for _, p := range ps {
			n = append(n, p.Name)
		}
		return strings.Join(n, ", ")
	}
	if got := names("/api/products/cheap?max=500"); got != "Espresso, Black tea, Green tea" {
		t.Errorf("cheap = %q", got)
	}
	if got := names("/api/products/search?q=tea"); got != "Black tea, Green tea, Teapot" {
		t.Errorf("search = %q", got)
	}
	post(t, base+"/api/products", `{"name":"Mocha 100%","price_cents":900,"stock":0}`)
	if got := names("/api/products/search?q=%25"); got != "Mocha 100%" {
		t.Errorf("search for %% = %q: Like must escape it", got)
	}
}

// A page has its items and says whether more follow.
func TestPaging(t *testing.T) {
	base, _ := start(t)
	seed(t, base)
	_, first := sitetest.Get(t, base+"/api/products/in-stock?size=2")
	_, second := sitetest.Get(t, base+"/api/products/in-stock?size=2&page=1")
	if !strings.Contains(first, `"Name":"Black tea"`) || !strings.Contains(first, `"Name":"Green tea"`) || !strings.Contains(first, `"has_next":true`) {
		t.Errorf("page 0 = %s", first)
	}
	if !strings.Contains(second, `"Name":"Teapot"`) || !strings.Contains(second, `"has_next":false`) || !strings.Contains(second, `"page":{"number":1,"size":2}`) {
		t.Errorf("page 1 = %s", second)
	}
}

// An order takes the stock and is recorded; a failed one leaves nothing,
// and its receipt is never sent.
func TestTransaction(t *testing.T) {
	base, _ := start(t)
	seed(t, base)
	if r := post(t, base+"/api/orders", `{"product_id":3,"quantity":2}`); r.Status != 200 {
		t.Fatalf("order = %d %s", r.Status, r.Body)
	}
	if r := post(t, base+"/api/orders", `{"product_id":3,"quantity":1}`); r.Status != 409 {
		t.Fatalf("order without stock = %d %s", r.Status, r.Body)
	}
	_, count := sitetest.Get(t, base+"/api/orders/count")
	_, stats := sitetest.Get(t, base+"/api/stats")
	if strings.TrimSpace(count) != `{"n":1}` {
		t.Errorf("orders = %s: the failed order's insert was not rolled back", count)
	}
	// Teapot sold out, Espresso had none: 2; stock 10*450 + 5*400; 1 receipt.
	if strings.TrimSpace(stats) != `{"sold_out":2,"stock_value_cents":6500,"receipts_sent":1}` {
		t.Errorf("stats = %s", stats)
	}
}
