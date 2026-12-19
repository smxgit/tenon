package main

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/smxgit/tenon"
	"github.com/smxgit/tenon/site/code/sitetest"
)

// recorder notes when it starts and stops.
type recorder struct {
	name string
	log  *[]string
}

func (r recorder) Start(context.Context) error { *r.log = append(*r.log, "start "+r.name); return nil }
func (r recorder) Stop(context.Context) error  { *r.log = append(*r.log, "stop "+r.name); return nil }

// Components start in the order they are added, and stop in reverse.
func TestStartStopOrder(t *testing.T) {
	var order []string
	app, err := sitetest.Launch(t, func(a *tenon.App) error {
		a.Add("first", recorder{"first", &order})
		if err := wire(a); err != nil {
			return err
		}
		a.Add("last", recorder{"last", &order})
		return nil
	}, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := sitetest.Get(t, app.URL+"/products"); code != 200 || !strings.Contains(body, `"tea"`) {
		t.Errorf("GET /products = %d %s", code, body)
	}
	if err := app.Stop(); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(order, ", "); got != "start first, start last, stop last, stop first" {
		t.Errorf("order = %s", got)
	}
	logs := app.Logs.String()
	if i, j := strings.Index(logs, "catalog loaded"), strings.Index(logs, "catalog closed"); i < 0 || j < i {
		t.Errorf("logs:\n%s", logs)
	}
}

// Need of a type nobody provided stops the start, naming the type.
func TestNeedMissing(t *testing.T) {
	_, err := sitetest.Launch(t, func(a *tenon.App) error {
		routes(a)
		return nil
	}, sitetest.Options{})
	if err == nil || !strings.Contains(err.Error(), "*main.Catalog") {
		t.Fatalf("err = %v", err)
	}
	t.Log(err)
}

// /livez says the process runs; /readyz follows the health checks.
func TestReadyz(t *testing.T) {
	var catalog *Catalog
	app, err := sitetest.Launch(t, func(a *tenon.App) error {
		err := wire(a)
		catalog = a.Need[*Catalog]()
		return err
	}, sitetest.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if code, body := sitetest.Get(t, app.Management+"/readyz"); code != 200 {
		t.Errorf("readyz = %d %s", code, body)
	}
	catalog.clear()
	code, body := sitetest.Get(t, app.Management+"/readyz")
	if code != 503 || !strings.Contains(body, `{"name":"catalog","status":"down"}`) || strings.Contains(body, "empty") {
		t.Errorf("readyz with an empty catalog = %d %s", code, body)
	}
	if !strings.Contains(app.Logs.String(), "the catalog is empty") {
		t.Errorf("the reason is not logged:\n%s", app.Logs.String())
	}
	if code, _ := sitetest.Get(t, app.Management+"/livez"); code != 200 {
		t.Errorf("livez = %d", code)
	}
	if code, _ := sitetest.Get(t, app.URL+"/readyz"); code != 404 {
		t.Errorf("readyz on the application port = %d, want 404", code)
	}
}

type failing struct{}

func (failing) Start(context.Context) error { return errors.New("no connection") }

// A Start that fails stops the start, and the components already started
// are stopped.
func TestStartFailure(t *testing.T) {
	var order []string
	_, err := sitetest.Launch(t, func(a *tenon.App) error {
		a.Add("first", recorder{"first", &order})
		a.Add("db", failing{})
		a.Add("last", recorder{"last", &order})
		return nil
	}, sitetest.Options{})
	if err == nil || !strings.Contains(err.Error(), "no connection") {
		t.Fatalf("err = %v", err)
	}
	if got := strings.Join(order, ", "); got != "start first, stop first" {
		t.Errorf("order = %s", got)
	}
}
