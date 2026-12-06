package pg

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

// TempDatabase creates an empty database on the server of serverURL, drops
// it when the test ends, and returns its URL. Tests that need PostgreSQL
// call it with the URL of a server they may create databases on.
func TempDatabase(t testing.TB, serverURL string) string {
	t.Helper()
	u, err := url.Parse(serverURL)
	if err != nil {
		t.Fatalf("pg: test server url: %v", err)
	}
	admin, err := Open(serverURL)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	name := "tenon_test_" + strings.ToLower(rand.Text()[:12])
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := admin.ExecContext(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("pg: create test database: %v", err)
	}
	t.Cleanup(func() {
		admin, err := Open(serverURL)
		if err != nil {
			return
		}
		defer admin.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := admin.ExecContext(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Errorf("pg: drop test database %s: %v", name, err)
		}
	})
	u.Path = "/" + fmt.Sprint(name)
	return u.String()
}
