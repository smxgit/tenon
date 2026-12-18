//go:build tenondev

package tenon

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/smxgit/tenon/internal/devhook"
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

// mailModule stands for the mail module: it reads the capture hook and
// registers its templates, as mail.Module does.
type mailModule struct{ capture *devhook.CaptureFunc }

func (m mailModule) Install(a *App) error {
	*m.capture = devhook.Capture(a)
	devhook.SetMail(a, devhook.MailSource{
		Names: func() []string { return []string{"welcome", "broken"} },
		Render: func(name string) (devhook.Preview, bool) {
			switch name {
			case "welcome":
				return devhook.Preview{Name: name, Subject: "Welcome, Zoë", HTML: "<p>Hi</p>", Text: "Hi"}, true
			case "broken":
				return devhook.Preview{Name: name, Error: "broken.sample.json: bad"}, true
			}
			return devhook.Preview{}, false
		},
	})
	return nil
}

func devSock(t *testing.T) (string, chan string) {
	t.Helper()
	dir, err := os.MkdirTemp("", "dv")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "d.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- string(b)
		w.WriteHeader(204)
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return sock, got
}

func TestDevCaptureWiring(t *testing.T) {
	sock, got := devSock(t)
	var capture devhook.CaptureFunc
	startMgmt(t, "unix", func(a *App) error {
		a.Install(mailModule{&capture})
		return helloWire(a)
	}, "TENON_DEV_SOCKET="+sock)
	if capture == nil {
		t.Fatal("no capture in the dev profile with TENON_DEV_SOCKET")
	}
	if err := capture(context.Background(), "a@x.test", []string{"b@y.test"}, []byte("raw")); err != nil {
		t.Fatal(err)
	}
	if body := <-got; !strings.Contains(body, `"from":"a@x.test"`) {
		t.Errorf("socket got %s", body)
	}
}

func TestNoCaptureWithoutSocketOrDev(t *testing.T) {
	var capture devhook.CaptureFunc
	startMgmt(t, "unix", func(a *App) error {
		a.Install(mailModule{&capture})
		return helloWire(a)
	})
	if capture != nil {
		t.Error("capture without TENON_DEV_SOCKET")
	}
	sock, _ := devSock(t)
	err := RunContext(context.Background(), func(a *App) error {
		a.Install(mailModule{&capture})
		return nil
	}, WithConfig(testConfig(baseYAML, "TENON_PROFILE=test", "TENON_DEV_SOCKET="+sock, "TENON_INSPECT=routes")),
		WithLogOutput(io.Discard), WithInspectOutput(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	if capture != nil {
		t.Error("capture outside the dev profile")
	}
}

func TestMailPreviewOverDevAPI(t *testing.T) {
	var capture devhook.CaptureFunc
	c, base := startMgmt(t, "unix", func(a *App) error {
		a.Install(mailModule{&capture})
		return helloWire(a)
	})
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/mail/preview"); code != 200 || body != `[{"name":"welcome"},{"name":"broken"}]` {
		t.Errorf("names = %d %s", code, body)
	}
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/mail/preview/welcome"); code != 200 || !strings.Contains(body, `"subject":"Welcome, Zoë"`) || !strings.Contains(body, `"html":"<p>Hi</p>"`) {
		t.Errorf("welcome = %d %s", code, body)
	}
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/mail/preview/broken"); code != 200 || !strings.Contains(body, `"error":"broken.sample.json: bad"`) {
		t.Errorf("broken = %d %s", code, body)
	}
	if code, _ := fetch(t, c, "GET", base+"/_tenon/api/mail/preview/nope"); code != 404 {
		t.Errorf("nope = %d", code)
	}
	if code, _ := fetch(t, c, "GET", base+"/_tenon/api/mail/preview"); code != 200 {
		t.Error("lost")
	}
}

func TestNoMailPreviewWithoutModule(t *testing.T) {
	c, base := startMgmt(t, "unix", helloWire)
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/mail/preview"); code != 404 || body != `{"error":"no mail"}` {
		t.Errorf("= %d %s", code, body)
	}
}

// jobsModule hands the dev side a fake jobs source and keeps the changed
// hook it finds.
type jobsModule struct{ changed *func() }

func (m jobsModule) Install(a *App) error {
	*m.changed = devhook.JobsChanged(a)
	devhook.SetJobs(a, devhook.JobsSource{
		List: func(context.Context, string, string) ([]devhook.Job, error) {
			return []devhook.Job{{ID: 1, Name: "welcome", Queue: "default", State: "queued", MaxAttempts: 10}}, nil
		},
		Stats: func(context.Context) (map[string]map[string]int, error) {
			return map[string]map[string]int{"default": {"queued": 1}}, nil
		},
	})
	return nil
}

func TestJobsOverDevAPI(t *testing.T) {
	sock, got := devSock(t)
	var changed func()
	c, base := startMgmt(t, "unix", func(a *App) error {
		a.Install(jobsModule{&changed})
		return helloWire(a)
	}, "TENON_DEV_SOCKET="+sock)
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/jobs"); code != 200 || !strings.Contains(body, `"name":"welcome"`) || !strings.Contains(body, `"default":{"queued":1}`) {
		t.Errorf("jobs = %d %s", code, body)
	}
	if changed == nil {
		t.Fatal("no changed hook in the dev profile with TENON_DEV_SOCKET")
	}
	changed()
	select {
	case <-got:
	case <-time.After(3 * time.Second):
		t.Error("the changed hook posted nothing to the dev socket")
	}
}

func TestNoJobsWithoutModule(t *testing.T) {
	c, base := startMgmt(t, "unix", helloWire)
	if code, body := fetch(t, c, "GET", base+"/_tenon/api/jobs"); code != 404 || body != `{"error":"no jobs"}` {
		t.Errorf("= %d %s", code, body)
	}
}
