//go:build tenondev

package tenon

import (
	"strings"
	"sync/atomic"
	"testing"
)

func TestDevAPIOnUnixManagement(t *testing.T) {
	c, base := startMgmt(t, "unix", helloWire)
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/routes"); code != 200 || !strings.Contains(body, `"/api/hello"`) {
		t.Errorf("routes = %d %s", code, body)
	}
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/config"); code != 200 || !strings.Contains(body, `"key":"management.addr"`) {
		t.Errorf("config = %d %s", code, body)
	}
	if code, _ := fetch(t, c, "GET", base+"/_tenon/api/migrations"); code != 404 {
		t.Errorf("migrations = %d, want 404 without database", code)
	}
}

func TestNoDevAPIOnTCPManagement(t *testing.T) {
	c, base := startMgmt(t, "127.0.0.1:0", helloWire)
	if code, _ := fetch(t, c, "GET", base+"/_tenon/api/routes"); code != 404 {
		t.Errorf("routes = %d, want 404 on a TCP management address", code)
	}
}

// With a database but no migrations set, the list is empty, not 404.
func TestDevAPIMigrationsWithDatabase(t *testing.T) {
	var n atomic.Int32
	c, base := startMgmt(t, "unix", func(a *App) error {
		a.Database(fakeDriver(&n, &n))
		return helloWire(a)
	}, "TENON_DATASOURCE_URL=fake://h/db")
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/migrations"); code != 200 || body != "[]" {
		t.Errorf("migrations = %d %q", code, body)
	}
	if code, body := fetch(t, c, "POST", base+"/_tenon/api/migrations/up"); code != 200 || body != `{"applied":[]}` {
		t.Errorf("migrate up = %d %q", code, body)
	}
}
